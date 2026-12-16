package history

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/expiry"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) {
	code := testiso.Main(m)
	gittest.RemoveTemplates()
	os.Exit(code)
}

const dir = "/work/orchard"

var (
	you     = proto.HistoryAuthor{Kind: proto.AuthorYou}
	session = proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Prunes"}
	nobody  = proto.HistoryAuthor{}
)

type fixture struct {
	*Book
	src   *FakeSource
	store *DiskStore
	now   time.Time
	lim   Limits
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store, err := OpenDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{src: NewFakeSource(), store: store, now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), lim: Limits{Age: 30 * 24 * time.Hour, Bytes: 1 << 30}}
	f.Book = f.reopen(t)
	return f
}

func (f *fixture) reopen(t *testing.T) *Book {
	t.Helper()
	b := Open(Options{Store: f.store, Source: f.src, Now: func() time.Time { return f.now }, Limits: func() Limits { return f.lim }})
	<-b.loaded // the tests read its fields
	return b
}

// reopenWith opens the Book again with commits kept in file.
func (f *fixture) reopenWith(t *testing.T, file CommitStore) *Book {
	t.Helper()
	b := Open(Options{Store: f.store, Source: f.src, Commits: file, Now: func() time.Time { return f.now }, Limits: func() Limits { return f.lim }})
	<-b.loaded // the tests read its fields
	return b
}

func (f *fixture) save(rel, text string, by proto.HistoryAuthor) {
	f.src.Put(dir, rel, []byte(text))
	f.Record(dir, rel, by)
	f.now = f.now.Add(time.Minute)
}

func texts(t *testing.T, f *fixture, rel string) []string {
	t.Helper()
	var out []string
	for _, e := range f.File(dir, rel) {
		_, data, err := f.Content(dir, rel, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(data))
	}
	return out
}

func blobs(t *testing.T, s *DiskStore) int {
	t.Helper()
	n := 0
	filepath.WalkDir(filepath.Join(s.dir, "blobs"), func(_ string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestVersionsAreKeptNewestFirstAndSameContentOnce(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "one", you)
	f.save("a.go", "one", you) // no change: no new version
	f.save("a.go", "two", session)
	f.save("b.go", "two", you) // another file, the same content
	if got := texts(t, f, "a.go"); !slices.Equal(got, []string{"two", "one"}) {
		t.Fatalf("a.go has %q", got)
	}
	if e := f.File(dir, "a.go")[0]; e.By != session || e.Size != 3 {
		t.Errorf("newest is %+v", e)
	}
	if n := blobs(t, f.store); n != 2 {
		t.Errorf("%d contents stored for two distinct ones", n)
	}
	// What was kept is there after a restart.
	if got := len(f.reopen(t).File(dir, "a.go")); got != 2 {
		t.Errorf("%d versions after reopening", got)
	}
}

func TestOnlyTextFilesOutsideGitAndNotIgnoredAreKept(t *testing.T) {
	f := newFixture(t)
	f.src.Ignore["build/out.js"] = true
	for rel, data := range map[string][]byte{
		".git/config":  []byte("[core]"),
		"sub/.GIT/x":   []byte("x"),
		"build/out.js": []byte("ignored"),
		"logo.png":     {0x89, 'P', 'N', 'G', 0, 0},
		"big.txt":      bytes.Repeat([]byte("a"), MaxSize+1),
	} {
		f.src.Put(dir, rel, data)
		f.Record(dir, rel, you)
		if n := len(f.File(dir, rel)); n != 0 {
			t.Errorf("%s has %d versions", rel, n)
		}
	}
}

// A session's edit can reach the watcher before the session's own report.
func TestAWriterClaimsAVersionJustSeenWithNone(t *testing.T) {
	f := newFixture(t)
	f.src.Put(dir, "a.go", []byte("edited"))
	f.Changed(dir, []string{"a.go"})
	f.now = f.now.Add(2 * time.Second)
	f.Record(dir, "a.go", session)
	if got := f.File(dir, "a.go"); len(got) != 1 || got[0].By != session {
		t.Fatalf("got %+v", got)
	}
	if got := f.reopen(t).File(dir, "a.go"); got[0].By != session {
		t.Errorf("the claim was not kept: %+v", got[0])
	}
	// Long after, the same content is not claimed.
	f.src.Put(dir, "b.go", []byte("x"))
	f.Changed(dir, []string{"b.go"})
	f.now = f.now.Add(time.Minute)
	f.Record(dir, "b.go", session)
	if got := f.File(dir, "b.go"); got[0].By != nobody {
		t.Errorf("claimed late: %+v", got[0])
	}
}

// A version seen with no writer, then the clock put back an hour: the time
// since it was seen is not known, so a writer of the same content does not
// claim it.
func TestAClockPutBackClaimsNoVersion(t *testing.T) {
	f := newFixture(t)
	f.src.Put(dir, "a.go", []byte("edited"))
	f.Changed(dir, []string{"a.go"})
	f.now = f.now.Add(-time.Hour)
	f.Record(dir, "a.go", session)
	if got := f.File(dir, "a.go"); len(got) != 1 || got[0].By != nobody {
		t.Errorf("claimed across the clock going back: %+v", got)
	}
}

func TestChangesWhileGitRunsAreGits(t *testing.T) {
	f := newFixture(t)
	f.src.Put(dir, "a.go", []byte("mine, not committed"))
	done := f.Git(dir, []string{"a.go"})
	// What git is about to replace is kept first.
	if got := f.File(dir, "a.go"); len(got) != 1 || got[0].By != nobody {
		t.Fatalf("before git: %+v", got)
	}
	f.src.Put(dir, "a.go", []byte("as committed"))
	f.Changed(dir, []string{"a.go"})
	f.save("c.go", "kept before", you)
	f.src.Put(dir, "c.go", []byte("pulled, in a folder not watched"))
	done()
	f.now = f.now.Add(time.Second)
	f.src.Put(dir, "b.go", []byte("merged in"))
	f.Changed(dir, []string{"b.go"})
	f.now = f.now.Add(time.Minute)
	f.src.Put(dir, "b.go", []byte("by hand"))
	f.Changed(dir, []string{"b.go"})
	git := proto.HistoryAuthor{Kind: proto.AuthorGit}
	if got := f.File(dir, "a.go")[0].By; got != git {
		t.Errorf("a.go during git: %+v", got)
	}
	if got := f.File(dir, "c.go"); len(got) != 2 || got[0].By != git {
		t.Errorf("c.go: %+v", got)
	}
	if got := f.File(dir, "b.go"); got[1].By != git || got[0].By != nobody {
		t.Errorf("b.go: %+v", got)
	}
}

func TestARestoreKeepsTheFileFirstSoItCanBeUndone(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "first", you)
	first := f.File(dir, "a.go")[0].ID
	f.src.Put(dir, "a.go", []byte("changed outside")) // not seen yet
	if err := f.Restore(dir, "a.go", first, ""); err != nil {
		t.Fatal(err)
	}
	if got := string(f.src.Get(dir, "a.go")); got != "first" {
		t.Fatalf("file holds %q", got)
	}
	got := f.File(dir, "a.go")
	if len(got) != 3 || !got[0].Restored || got[0].By != you || got[1].Restored {
		t.Fatalf("versions %+v", got)
	}
	// Undo: restore what was there before.
	if err := f.Restore(dir, "a.go", got[1].ID, ""); err != nil || string(f.src.Get(dir, "a.go")) != "changed outside" {
		t.Fatalf("undo gave %q, %v", f.src.Get(dir, "a.go"), err)
	}
	// A deleted file comes back.
	f.src.Put(dir, "a.go", nil)
	if err := f.Restore(dir, "a.go", first, ""); err != nil || string(f.src.Get(dir, "a.go")) != "first" {
		t.Fatalf("deleted file: %q, %v", f.src.Get(dir, "a.go"), err)
	}
	// A file that cannot be kept first is not replaced.
	f.src.Put(dir, "a.go", []byte{0, 1, 2})
	if err := f.Restore(dir, "a.go", first, ""); err != ErrNotKept || f.src.Get(dir, "a.go")[0] != 0 {
		t.Errorf("binary file: %v", err)
	}
	if err := f.Restore(dir, "a.go", "999", ""); err != ErrNotFound {
		t.Errorf("unknown version: %v", err)
	}
}

// addRefused is a store that cannot keep anything new.
type addRefused struct{ *DiskStore }

func (addRefused) Add(Entry, []byte) error { return errors.New("disk full") }

// A restore keeps the file first so that it can be undone. When it cannot keep
// it, the file is left alone.
func TestARestoreThatCannotKeepTheFileLeavesItAlone(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "first", you)
	first := f.File(dir, "a.go")[0].ID
	f.src.Put(dir, "a.go", []byte("changed outside")) // not seen yet
	b := Open(Options{Store: addRefused{f.store}, Source: f.src, Now: func() time.Time { return f.now }, Limits: func() Limits { return f.lim }})
	if err := b.Restore(dir, "a.go", first, ""); err == nil {
		t.Error("the restore went ahead without keeping the file")
	}
	if got := string(f.src.Get(dir, "a.go")); got != "changed outside" {
		t.Errorf("the file holds %q, want it left as it was", got)
	}
}

// A version history cannot keep is said in the host's log, not lost without a
// word.
func TestAVersionThatCannotBeKeptIsLogged(t *testing.T) {
	f := newFixture(t)
	var logged bytes.Buffer
	b := Open(Options{Store: addRefused{f.store}, Source: f.src, Now: func() time.Time { return f.now }, Limits: func() Limits { return f.lim },
		Log: log.New(&logged, "", 0)})
	f.src.Put(dir, "a.go", []byte("first"))
	b.Record(dir, "a.go", you)
	if got := logged.String(); !strings.Contains(got, "history: recording a version: disk full") {
		t.Errorf("logged %q", got)
	}
}

func TestPruningDropsOldVersionsThenTheOldestPastTheSizeLimit(t *testing.T) {
	f := newFixture(t)
	f.save("old.go", "from last month", you)
	f.now = f.now.Add(40 * 24 * time.Hour)
	f.save("d.go", "dddd", you)
	f.save("c.go", "aaaa", you)
	f.save("b.go", "bbbb", you)
	f.save("a.go", "aaaa", you) // the same content as c.go's counts once
	// Two distinct contents, and the log lines of the three newest versions.
	f.lim.Bytes = 8
	for _, rel := range []string{"a.go", "b.go", "c.go"} {
		f.lim.Bytes += Entry{Dir: dir, Path: rel}.logBytes()
	}
	if err := f.Prune(); err != nil {
		t.Fatal(err)
	}
	if n := len(f.File(dir, "old.go")); n != 0 {
		t.Error("a version older than the age limit was kept")
	}
	if n := len(f.File(dir, "d.go")); n != 0 {
		t.Error("the oldest version past the size limit was kept")
	}
	for _, rel := range []string{"a.go", "b.go", "c.go"} {
		if n := len(f.File(dir, rel)); n != 1 {
			t.Errorf("%s keeps %d versions", rel, n)
		}
	}
	if n := blobs(t, f.store); n != 2 {
		t.Errorf("%d contents left for two distinct ones", n)
	}
	if got := len(f.reopen(t).Folder(dir, "")); got != 3 {
		t.Errorf("%d files after reopening", got)
	}
}

// Every version is a line of the log, so versions that repeat a content
// still count towards the size limit. A file switched between two contents
// all day must not grow the log without end.
func TestVersionsOfRepeatedContentCountTowardsTheLimit(t *testing.T) {
	f := newFixture(t)
	f.lim.Bytes = 64 << 10
	for i := range 3000 {
		f.save("flip.go", []string{"on", "off"}[i%2], you)
	}
	if n := len(f.File(dir, "flip.go")); n > 1000 {
		t.Errorf("%d versions of two contents are kept under a 64 KB limit", n)
	}
}

func TestAFolderListsItsFilesDeletedOnesIncluded(t *testing.T) {
	f := newFixture(t)
	f.save("src/a.go", "a", you)
	f.save("src/deep/b.go", "b", you)
	f.save("src/deep/b.go", "b2", you)
	f.save("srcx/c.go", "c", you)
	f.src.Put(dir, "src/deep/b.go", nil)
	got := f.Folder(dir, "src")
	if len(got) != 2 || got[0].Latest.Path != "src/deep/b.go" || got[0].Count != 2 || got[0].Exists || !got[1].Exists {
		t.Fatalf("got %+v", got)
	}
	if n := len(f.Folder(dir, "")); n != 3 {
		t.Errorf("the checkout lists %d files", n)
	}
}

// Checkouts asks git which files it ignores, and reads no file too large to
// keep.
// When git cannot say what a repository ignores, nothing in it is kept: an
// ignored .env or build output must not be copied into the history because
// git failed.
// One damaged line in the log, however long, costs only itself: the versions
// before and after it are still listed, the last line included when no newline
// follows it.
func TestALongDamagedLogLineIsSkipped(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "first", you)
	log, err := os.OpenFile(f.store.logPath(), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = log.WriteString(strings.Repeat("x", 2<<20) + "\n")
	if cerr := log.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
	f.save("a.go", "second", you)
	data, err := os.ReadFile(f.store.logPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.store.logPath(), bytes.TrimSuffix(data, []byte("\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := f.store.Entries()
	if err != nil || len(entries) != 2 {
		t.Fatalf("Entries = %d entries, %v; want both versions", len(entries), err)
	}
}

func TestARepositoryGitCannotReadKeepsNothing(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "index"), []byte("not an index"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := Checkouts{}.Ignored(repo, []string{".env", "main.go"})
	if !got[".env"] || !got["main.go"] {
		t.Errorf("ignored with a broken index: %v", got)
	}
	// A folder that is no repository ignores nothing.
	if got := (Checkouts{}).Ignored(t.TempDir(), []string{"main.go"}); len(got) != 0 {
		t.Errorf("ignored outside a repository: %v", got)
	}
}

// In a folder of repositories each repository says what it ignores, and a
// file outside them all is kept.
func TestEachRepositoryOfAFolderSaysWhatItIgnores(t *testing.T) {
	root := gittest.MultiRepo(t)
	got := Checkouts{}.Ignored(root, []string{"api/out/build.log", "api/README.md", "libs/shared/out/build.log", "notes.md", "out/x"})
	want := map[string]bool{"api/out/build.log": true, "libs/shared/out/build.log": true}
	if !maps.Equal(got, want) {
		t.Errorf("Ignored = %v, want %v", got, want)
	}
}

// A worktree of one of the repositories, made beside it in the folder as
// New worktree makes one, ignores what its repository ignores. Its .git is a
// file, and its files were asked of no repository, so its build output was
// kept.
func TestAWorktreeInAFolderOfRepositoriesSaysWhatItIgnores(t *testing.T) {
	root := gittest.MultiRepo(t)
	topic := filepath.Join(root, "api-topic")
	gittest.Run(t, filepath.Join(root, "api"), "worktree", "add", "-q", "-b", "topic", topic)
	if err := os.MkdirAll(filepath.Join(topic, "out"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(topic, "out", "build.log"), []byte("built\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := Checkouts{}.Ignored(root, []string{"api-topic/out/build.log", "api-topic/README.md", "api/out/build.log"})
	want := map[string]bool{"api-topic/out/build.log": true, "api/out/build.log": true}
	if !maps.Equal(got, want) {
		t.Errorf("Ignored = %v, want %v", got, want)
	}
}

// In a folder of repositories a file's committed version, kept before git
// first changes it, is read from its own repository's HEAD.
func TestEachRepositoryOfAFolderGivesItsCommittedFiles(t *testing.T) {
	root := gittest.MultiRepo(t)
	got, _ := Checkouts{}.Committed(root, []string{"api/README.md", "libs/shared/README.md", "notes.md"})
	if len(got) != 2 || string(got["api/README.md"]) != "# api\n" || string(got["libs/shared/README.md"]) != "# libs/shared\n" {
		t.Errorf("Committed = %q", got)
	}
}

func TestCheckoutsSkipIgnoredAndLargeFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	write := func(rel string, data []byte) {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", []byte("dist/\n*.log\n"))
	write("dist/app.js", []byte("x"))
	write("run.log", []byte("x"))
	write("main.go", []byte("package main"))
	write("big.txt", bytes.Repeat([]byte("a"), MaxSize+1))
	// More paths than fit one command line: the ignored ones are at the end.
	var many []string
	for i := range 2000 {
		many = append(many, fmt.Sprintf("src/a-long-folder-name/file-%d.go", i))
	}
	many = append(many, "dist/app.js", "run.log", "main.go", "with space.go")
	got := Checkouts{}.Ignored(repo, many)
	if !got["dist/app.js"] || !got["run.log"] || got["main.go"] || len(got) != 2 {
		t.Errorf("ignored: %v", got)
	}
	if _, err := (Checkouts{}).Read(repo, ".git/config"); err != ErrNotKept {
		t.Errorf("read git's own file: %v", err)
	}
	if _, err := (Checkouts{}).Read(repo, "big.txt"); err != ErrNotKept {
		t.Errorf("read a file over the limit: %v", err)
	}
	if b, err := (Checkouts{}).Read(repo, "main.go"); err != nil || !strings.HasPrefix(string(b), "package") {
		t.Errorf("read %q, %v", b, err)
	}
	if (Checkouts{}).Exists(repo, "gone.go") || !(Checkouts{}).Exists(repo, "main.go") {
		t.Error("Exists is wrong")
	}
	// A file restored after its folder was deleted gets the folder back.
	if err := (Checkouts{}).Write(repo, "gone/deeper/x.go", "", []byte("x")); err != nil || !(Checkouts{}).Exists(repo, "gone/deeper/x.go") {
		t.Errorf("restoring into a deleted folder: %v", err)
	}
	if err := (Checkouts{}).Write(repo, "gone/y.go", "", []byte("y")); err != nil {
		t.Errorf("restoring beside a folder that is there: %v", err)
	}
}

// One file saved again and again, a generated one say, must not push out the
// only earlier version of another file changed minutes before, nor the last
// version of one since deleted: its own older versions go first.
func TestOneChurningFileGivesUpItsOwnOldVersionsFirst(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "before the change", you)
	f.save("a.go", "after the change", you)
	f.save("gone.go", "the last of a deleted file", you)
	f.src.Put(dir, "gone.go", nil)
	big := strings.Repeat("x", 1000)
	for i := range 20 {
		f.save("big.json", big+strconv.Itoa(i), you)
	}
	f.lim.Bytes = 8 << 10
	if err := f.Prune(); err != nil {
		t.Fatal(err)
	}
	if got := texts(t, f, "a.go"); len(got) != 2 {
		t.Errorf("a.go keeps %q", got)
	}
	if got := texts(t, f, "gone.go"); len(got) != 1 {
		t.Errorf("the deleted file keeps %q", got)
	}
	if n := len(f.File(dir, "big.json")); n < 2 || n >= 20 {
		t.Errorf("big.json keeps %d versions", n)
	}
}

// A write the disk had no room for leaves a line with no newline. The next
// entry is its own line all the same, and is listed.
func TestAnEntryAfterAWriteCutShortIsKept(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenDisk(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(Entry{ID: "1", Dir: "/w", Path: "a.txt", Hash: "aaa111"}, []byte("one")); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(s.logPath(), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"op":"add","entry":{"id":"2","di`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := s.Add(Entry{ID: "3", Dir: "/w", Path: "a.txt", Hash: "ccc333"}, []byte("three")); err != nil {
		t.Fatal(err)
	}
	all, err := s.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range all {
		ids = append(ids, e.ID)
	}
	if !slices.Equal(ids, []string{"1", "3"}) {
		t.Errorf("listed %v, want [1 3]", ids)
	}
}

// An undo restores only while the file is as it left it: a write history never
// saw, such as one from a terminal, is not overwritten.
func TestARestoreWhileAVersionLeavesALaterWriteAlone(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "before", you)
	f.save("a.go", "replaced", you)
	got := f.File(dir, "a.go")
	before, replaced := got[1].ID, got[0].ID
	f.src.Put(dir, "a.go", []byte("edited in a terminal")) // not seen
	if err := f.Restore(dir, "a.go", before, replaced); err != ErrChanged {
		t.Fatalf("restore over an unseen write: %v", err)
	}
	if got := string(f.src.Get(dir, "a.go")); got != "edited in a terminal" {
		t.Fatalf("file holds %q", got)
	}
	f.src.Put(dir, "a.go", nil)
	if err := f.Restore(dir, "a.go", before, replaced); err != ErrChanged {
		t.Errorf("restore over a deleted file: %v", err)
	}
	f.src.Put(dir, "a.go", []byte("replaced"))
	if err := f.Restore(dir, "a.go", before, replaced); err != nil || string(f.src.Get(dir, "a.go")) != "before" {
		t.Fatalf("restore while unchanged: %q, %v", f.src.Get(dir, "a.go"), err)
	}
	if err := f.Restore(dir, "a.go", before, "999"); err != ErrNotFound {
		t.Errorf("an unknown while version: %v", err)
	}
}

// Keeping records the bytes it is given and names their version: the same
// bytes again are the version already kept, and a file history does not keep
// has none.
func TestKeepingNamesTheVersionOfTheBytesGiven(t *testing.T) {
	f := newFixture(t)
	keep := f.Keeping(dir, []string{"a.go", "bin.dat"})
	before := keep("a.go", []byte("before"), nobody)
	if again := keep("a.go", []byte("before"), you); again != before || before == "" {
		t.Errorf("the same bytes were kept as %q, then %q", before, again)
	}
	after := keep("a.go", []byte("after"), you)
	if _, data, err := f.Content(dir, "a.go", after); err != nil || string(data) != "after" || after == before {
		t.Errorf("version %q holds %q, %v", after, data, err)
	}
	if id := keep("b.go", []byte("not asked for"), you); id != "" {
		t.Errorf("a file not named was kept as %q", id)
	}
	if id := keep("bin.dat", []byte{0, 1, 2}, you); id != "" {
		t.Errorf("a binary file was kept as %q", id)
	}
}

// slowRead is a store whose log takes until read is closed to read, or fails
// to read when broken is set.
type slowRead struct {
	*DiskStore
	read   chan struct{}
	broken bool
}

func (s slowRead) Entries() ([]Entry, error) {
	<-s.read
	if s.broken {
		return nil, errors.New("access denied")
	}
	return s.DiskStore.Entries()
}

// A long history is read after Open returns, so that the host can answer while
// it reads, and a version recorded meanwhile waits for it rather than being
// numbered over one already kept.
func TestOpenReturnsBeforeTheHistoryIsRead(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "first", you)
	slow := slowRead{DiskStore: f.store, read: make(chan struct{})}
	b := Open(Options{Store: slow, Source: f.src, Now: func() time.Time { return f.now }, Limits: func() Limits { return f.lim }})
	recorded := make(chan struct{})
	go func() {
		f.src.Put(dir, "a.go", []byte("second"))
		b.Record(dir, "a.go", you)
		close(recorded)
	}()
	select {
	case <-recorded:
		t.Fatal("a version was recorded before the history was read")
	case <-time.After(50 * time.Millisecond):
	}
	close(slow.read)
	<-recorded
	got := b.File(dir, "a.go")
	if len(got) != 2 || got[0].ID == got[1].ID {
		t.Errorf("versions %+v, want the first and the second with their own ids", got)
	}
}

// A history that cannot be read leaves the host running, keeping nothing, and
// does not write over what the store holds.
func TestAHistoryThatCannotBeReadKeepsNothing(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "first", you)
	var logged bytes.Buffer
	slow := slowRead{DiskStore: f.store, read: make(chan struct{}), broken: true}
	close(slow.read)
	b := Open(Options{Store: slow, Source: f.src, Now: func() time.Time { return f.now }, Limits: func() Limits { return f.lim }, Log: log.New(&logged, "", 0)})
	f.src.Put(dir, "a.go", []byte("second"))
	b.Record(dir, "a.go", you)
	if got := b.File(dir, "a.go"); len(got) != 0 {
		t.Errorf("listed %+v while history is off", got)
	}
	if !strings.Contains(logged.String(), "access denied") {
		t.Errorf("logged %q", logged.String())
	}
	f.Book = f.reopen(t)
	if got := texts(t, f, "a.go"); !slices.Equal(got, []string{"first"}) {
		t.Errorf("the store holds %q, want it as it was", got)
	}
}

// A replace's Keep waits for the history to be read too, so the versions it
// names are not numbered over ones already kept.
func TestKeepWaitsForTheHistoryToBeRead(t *testing.T) {
	f := newFixture(t)
	f.save("a.go", "first", you)
	slow := slowRead{DiskStore: f.store, read: make(chan struct{})}
	b := Open(Options{Store: slow, Source: f.src, Now: func() time.Time { return f.now }, Limits: func() Limits { return f.lim }})
	keep := b.Keeping(dir, []string{"a.go"})
	kept := make(chan string, 1)
	go func() { kept <- keep("a.go", []byte("replaced"), you) }()
	select {
	case id := <-kept:
		t.Fatalf("version %q was kept before the history was read", id)
	case <-time.After(50 * time.Millisecond):
	}
	close(slow.read)
	id := <-kept
	got := b.File(dir, "a.go")
	if len(got) != 2 || got[0].ID != id || got[1].ID == id {
		t.Errorf("kept %q, versions %+v", id, got)
	}
}

// A kept content over MaxSize, which the book never writes, is refused, not
// read whole.
func TestABlobOverMaxSizeIsRefused(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenDisk(dir)
	if err != nil {
		t.Fatal(err)
	}
	const hash = "abcdef"
	p, err := s.blobPath(hash)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, bytes.Repeat([]byte("x"), MaxSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := s.Blob(hash); err != nil || len(data) != MaxSize {
		t.Fatalf("a blob of MaxSize: %d bytes, %v", len(data), err)
	}
	if err := os.WriteFile(p, bytes.Repeat([]byte("x"), MaxSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := s.Blob(hash); err == nil {
		t.Errorf("a blob over MaxSize was read, %d bytes", len(data))
	}
}

// A clock set forward past the age limit, and back before a prune
// expiry.Confirm later, takes no version: the findings are kept on disk, so a restart in
// between does not hurry it either.
func TestAClockSetForwardTakesNoHistory(t *testing.T) {
	seen := filepath.Join(t.TempDir(), "past-age.json")
	store, err := OpenDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	open := func() *Book {
		b := Open(Options{Store: store, Source: NewFakeSource(), Seen: seen, Now: func() time.Time { return now },
			Limits: func() Limits { return Limits{Age: 30 * 24 * time.Hour, Bytes: 1 << 30} }})
		<-b.loaded
		return b
	}
	b := open()
	b.o.Source.(*FakeSource).Put(dir, "a.go", []byte("kept"))
	b.Record(dir, "a.go", you)
	if n := len(b.File(dir, "a.go")); n != 1 {
		t.Fatalf("recorded %d versions", n)
	}
	real := now
	now = now.AddDate(0, 2, 0)
	if err := b.Prune(); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	b = open() // a restart, with the clock still wrong
	now = real.Add(expiry.Confirm)
	b = open()
	if err := b.Prune(); err != nil {
		t.Fatal(err)
	}
	if n := len(b.File(dir, "a.go")); n != 1 {
		t.Fatalf("a clock set forward took the history: %d versions", n)
	}
	// Truly past the limit, found so by two prunes Confirm apart, it goes.
	now = real.AddDate(0, 2, 0)
	if err := b.Prune(); err != nil {
		t.Fatal(err)
	}
	now = now.Add(expiry.Confirm)
	b = open()
	if err := b.Prune(); err != nil {
		t.Fatal(err)
	}
	if n := len(b.File(dir, "a.go")); n != 0 {
		t.Fatalf("a version past the limit at two prunes was kept: %d", n)
	}
}
