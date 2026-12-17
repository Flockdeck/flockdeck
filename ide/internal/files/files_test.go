package files

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

var git = gittest.Run

func TestMain(m *testing.M) {
	code := testiso.Main(m)
	gittest.RemoveTemplates()
	os.Exit(code)
}

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantCode(t *testing.T, err error, code proto.Code) {
	t.Helper()
	var e *proto.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Errorf("error %v, want code %s", err, code)
	}
}

// A delete waits for a save that has checked the file's version to finish,
// so it cannot land between the check and the rename and have the save bring
// the file back.
func TestADeleteWaitsForASaveInProgress(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	writes.Lock() // as Write holds it from the check to the rename
	done := make(chan error, 1)
	go func() { done <- Delete(dir, "a.txt") }()
	select {
	case err := <-done:
		writes.Unlock()
		t.Fatalf("the delete did not wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	writes.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
}

// Links that lead to each other never resolve. Each check that follows them
// refuses rather than looping or letting the path through: a read, the .git
// check and the state directory check.
func TestALinkCycleIsRefusedEverywhere(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	dirLink(t, a, b)
	dirLink(t, b, a)
	if _, _, err := Read(dir, "a/x"); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Errorf("Read through the cycle: %v", err)
	}
	if !InGit(dir, "a") {
		t.Error("InGit let a path it could not resolve through")
	}
	Protect(t.TempDir()) // a state directory that exists
	defer Protect(filepath.Join(dir, "nothing"))
	if !Protected(filepath.Join(dir, "a", "x")) {
		t.Error("Protected let a path it could not resolve through")
	}
}

// A save replaces the file with a new one, which keeps the old one's
// permissions: a script stays executable.
func TestASaveKeepsTheFilesMode(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps no execute bit")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(path, []byte("one"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, "run.sh", Version([]byte("one")), []byte("two")); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("mode after the save: %v, %v", fi.Mode().Perm(), err)
	}
}

// A read-only file is not saved over, on any system, and says why: renamed
// over, it was replaced without a word on Linux and macOS, and on Windows the
// save failed with "Access is denied". Nothing is left beside it.
func TestASaveRefusesAReadOnlyFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "locked.txt")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	err := Write(dir, "locked.txt", Version([]byte("one")), []byte("two"))
	if pe, ok := errors.AsType[*proto.Error](err); !ok || pe.Code != proto.CodeInvalid || !strings.Contains(pe.Message, "read-only") {
		t.Fatalf("saving a read-only file: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "one" {
		t.Errorf("the file is now %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left beside it: %v", entries)
	}
}

// A file kept after it was deleted, whose folder went too, is refused with
// the folder named, not "there is nothing at that path".
func TestASaveIntoAFolderThatIsGoneSaysSo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	err := Write(dir, "gone/sub/a.txt", "", []byte("mine"))
	if pe, ok := errors.AsType[*proto.Error](err); !ok || pe.Code != proto.CodeNotFound || !strings.Contains(pe.Message, "gone/sub is gone") {
		t.Fatalf("saving into a folder that is gone: %v", err)
	}
}

func TestSaveRefusesAChangedFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a.txt", "one")
	_, v, err := Read(dir, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, "a.txt", v, []byte("two")); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Write(dir, "a.txt", v, []byte("three")), proto.CodeConflict)
	wantCode(t, Write(dir, "a.txt", "", []byte("three")), proto.CodeConflict)
	wantCode(t, Write(dir, "gone.txt", v, []byte("three")), proto.CodeConflict)
	if got := get(t, dir, "a.txt"); got != "two" {
		t.Errorf("file holds %q", got)
	}
	if err := Write(dir, "new.txt", "", []byte("n")); err != nil {
		t.Fatal(err)
	}
	if res, err := Tree(dir, ""); err != nil || len(res.Entries) != 2 {
		t.Errorf("a temporary file was left: %v %v", res.Entries, err)
	}
	wantCode(t, Write(dir, "big", "", make([]byte, proto.MaxFileSize+1)), proto.CodeTooLarge)
}

func TestPathsCannotLeaveTheCheckout(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "project")
	put(t, base, "secret.txt", "s")
	put(t, dir, "a.txt", "a")
	put(t, dir, ".git/config", "c")
	bad := []string{"../secret.txt", "a/../../secret.txt", "/etc/passwd", `..\secret.txt`, "x\x00y"}
	if runtime.GOOS == "windows" {
		bad = append(bad, "C:/Windows/win.ini", "a.txt:stream", "NUL")
	}
	for _, p := range bad {
		if _, _, err := Read(dir, p); err == nil {
			t.Errorf("read %q", p)
		}
		if err := Write(dir, p, "", []byte("x")); err == nil {
			t.Errorf("wrote %q", p)
		}
		if err := Delete(dir, p); err == nil {
			t.Errorf("deleted %q", p)
		}
		if err := Rename(dir, "a.txt", p); err == nil {
			t.Errorf("renamed to %q", p)
		}
	}
	for _, p := range []string{"", ".", ".git", ".git/config", ".GIT/config", ".git./config", "sub/.git"} {
		wantCode(t, Delete(dir, p), proto.CodeInvalid)
		wantCode(t, Create(dir, p, proto.KindFile, nil), proto.CodeInvalid)
	}
	if get(t, base, "secret.txt") != "s" || get(t, dir, ".git/config") != "c" {
		t.Error("something outside was changed")
	}
}

// dirLink makes link lead to the folder at target, an absolute path: a junction
// on Windows, which needs no privilege where a symlink may, and a symlink
// elsewhere.
func dirLink(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v %s", err, out)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestLinksCannotLeaveTheCheckout(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "project")
	put(t, base, "outside/secret.txt", "s")
	put(t, dir, "a.txt", "a")
	link := filepath.Join(dir, "out")
	target := filepath.Join(base, "outside")
	dirLink(t, link, target)
	if _, _, err := Read(dir, "out/secret.txt"); err == nil {
		t.Error("read through the link")
	}
	if _, err := Tree(dir, "out"); err == nil {
		t.Error("listed through the link")
	}
	if err := Write(dir, "out/new.txt", "", []byte("x")); err == nil {
		t.Error("wrote through the link")
	}
	if err := Delete(dir, "out/secret.txt"); err == nil {
		t.Error("deleted through the link")
	}
	if err := Delete(dir, "out"); err != nil {
		t.Errorf("deleting the link itself: %v", err)
	}
	if get(t, base, "outside/secret.txt") != "s" {
		t.Error("the file outside was changed")
	}
}

func TestSaveThroughALinkInsideKeepsTheLink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "real.txt", "one")
	if err := os.Symlink("real.txt", filepath.Join(dir, "link.txt")); err != nil {
		t.Skip("no permission to make symlinks here")
	}
	_, v, err := Read(dir, "link.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, "link.txt", v, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "link.txt")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if get(t, dir, "real.txt") != "two" {
		t.Error("the target was not saved")
	}
}

func TestATreeOfTenThousandFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for i := range 10000 {
		put(t, dir, fmt.Sprintf("file%05d.txt", i), "")
	}
	put(t, dir, "zdir/x", "")
	res, err := Tree(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 10001 || res.Truncated {
		t.Fatalf("%d entries, truncated %v", len(res.Entries), res.Truncated)
	}
	if res.Entries[0].Name != "zdir" || res.Entries[1].Name != "file00000.txt" {
		t.Errorf("order: %s, %s", res.Entries[0].Name, res.Entries[1].Name)
	}
	if b, _ := json.Marshal(res); len(b) > proto.MaxControl-128 {
		t.Errorf("%d bytes does not fit a response", len(b))
	}
}

func TestCreateRenameDelete(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := Create(dir, "d", proto.KindDir, nil); err != nil {
		t.Fatal(err)
	}
	if err := Create(dir, "d/a.txt", proto.KindFile, nil); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Create(dir, "d/a.txt", proto.KindFile, nil), proto.CodeConflict)
	wantCode(t, Create(dir, "no/a.txt", proto.KindFile, nil), proto.CodeNotFound)
	put(t, dir, "d/b.txt", "b")
	wantCode(t, Rename(dir, "d/a.txt", "d/b.txt"), proto.CodeConflict)
	wantCode(t, Rename(dir, "d/none", "d/c"), proto.CodeNotFound)
	if err := Rename(dir, "d/b.txt", "d/B.txt"); err != nil {
		t.Fatalf("change of case: %v", err)
	}
	if err := Delete(dir, "d"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Delete(dir, "d"), proto.CodeNotFound)
}

func TestProjectsSurviveARestartAndKeepOtherSettings(t *testing.T) {
	t.Parallel()
	state, root := t.TempDir(), t.TempDir()
	put(t, state, "config.json", `{"theme":"dark"}`)
	p, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Open("relative")
	wantCode(t, err, proto.CodeInvalid)
	_, err = p.Open(filepath.Join(root, "none"))
	wantCode(t, err, proto.CodeNotFound)
	a, err := p.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	again, err := p.Open(root + string(filepath.Separator))
	if err != nil || again.ID != a.ID {
		t.Errorf("opened twice: %v %v", again, err)
	}
	if _, err := p.Rename(a.ID, " shop "); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetPullMode(a.ID, proto.PullRebase); err != nil {
		t.Fatal(err)
	}
	_, err = p.SetPullMode(a.ID, "ff")
	wantCode(t, err, proto.CodeInvalid)
	if _, err := p.SetFormatOnSave(a.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetRerunOnSave(a.ID, true); err != nil {
		t.Fatal(err)
	}
	p, err = OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	if l := p.List(); len(l) != 1 || l[0].Name != "shop" || l[0].ID != a.ID || p.PullMode(a.ID) != proto.PullRebase || !l[0].FormatOnSave || !l[0].RerunOnSave {
		t.Fatalf("after restart: %+v", l)
	}
	if _, err := p.SetPullMode(a.ID, ""); err != nil || p.PullMode(a.ID) != "" {
		t.Errorf("forgetting the pull mode: %v", err)
	}
	if !strings.Contains(get(t, state, "config.json"), `"theme": "dark"`) {
		t.Error("another setting was lost")
	}
	_, err = p.Checkout(proto.CheckoutParams{ProjectID: a.ID, Checkout: state})
	wantCode(t, err, proto.CodeNotFound)
	if err := p.Close(a.ID); err != nil || len(p.List()) != 0 {
		t.Errorf("close: %v", err)
	}
}

// A damaged config.json, or one whose project list is damaged, is moved
// aside and kept, and the host starts with no projects: the next save does
// not write over it.
func TestADamagedConfigIsSetAside(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{"not JSON": "{", "a damaged list": `{"projects": 3, "theme": "dark"}`} {
		state := t.TempDir()
		path := filepath.Join(state, "config.json")
		put(t, state, "config.json", text)
		p, err := OpenProjects(state)
		if err != nil || len(p.List()) != 0 {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s: still in place", name)
		}
		kept, _ := filepath.Glob(path + ".damaged-*")
		if len(kept) != 1 || get(t, state, filepath.Base(kept[0])) != text {
			t.Errorf("%s: kept %v", name, kept)
		}
	}
}

// A closed project is kept so that opening its folder again gives it back.
// Once it falls off the closed list it is forgotten, and each that kept
// things under its id is told.
func TestAProjectPastTheClosedListIsForgotten(t *testing.T) {
	t.Parallel()
	p, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var forgotten, alsoTold []string
	p.WhenForgotten(func(id string) { forgotten = append(forgotten, id) })
	p.WhenForgotten(func(id string) { alsoTold = append(alsoTold, id) })
	var first string
	for i := range maxClosed + 1 {
		dir := filepath.Join(t.TempDir(), fmt.Sprint("p", i))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		x, err := p.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = x.ID
		}
		if err := p.Close(x.ID); err != nil {
			t.Fatal(err)
		}
		if i == 0 && (!p.Known(first) || len(forgotten) != 0) {
			t.Fatal("a closed project was forgotten at once")
		}
	}
	if len(forgotten) != 1 || forgotten[0] != first || p.Known(first) {
		t.Errorf("forgotten %v, want %s", forgotten, first)
	}
	if !slices.Equal(alsoTold, forgotten) {
		t.Errorf("the second to ask was told %v", alsoTold)
	}
}

func hits(t *testing.T, out []byte) []string {
	t.Helper()
	var got []string
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var h proto.SearchHit
		if err := json.Unmarshal(line, &h); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s:%d:%d", h.Path, h.Line, h.Col))
	}
	return got
}

func TestSearchSkipsIgnoredAndBinaryFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	put(t, dir, ".gitignore", "build/\n")
	put(t, dir, "src/a.txt", "x\né𐐷 Needle here needle\n")
	put(t, dir, "build/b.txt", "needle")
	put(t, dir, "bin", "needle\x00")
	var out bytes.Buffer
	if err := Search(context.Background(), dir, Query{Text: "needle"}, &out); err != nil {
		t.Fatal(err)
	}
	// é is one UTF-16 unit and 𐐷 two, then a space.
	if got := hits(t, out.Bytes()); !slices.Equal(got, []string{"src/a.txt:2:5"}) {
		t.Errorf("hits %v", got)
	}
	out.Reset()
	if err := Search(context.Background(), dir, Query{Text: "needle", CaseSensitive: true}, &out); err != nil {
		t.Fatal(err)
	}
	if got := hits(t, out.Bytes()); !slices.Equal(got, []string{"src/a.txt:2:17"}) {
		t.Errorf("case sensitive hits %v", got)
	}
	names, err := Names(context.Background(), dir)
	if err != nil || !slices.Equal(names.Paths, []string{".gitignore", "bin", "src/a.txt"}) {
		t.Errorf("names %v %v", names.Paths, err)
	}
}

// A search reads the next files while it looks at one. Its hits still come
// in the order of the files, and a search cancelled ends with its error.
func TestSearchHitsKeepTheOrderOfTheFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var want []string
	for i := range 3 * readAhead {
		name := fmt.Sprintf("f%02d.txt", i)
		put(t, dir, name, "hay\nneedle\n")
		want = append(want, name+":2:1")
	}
	put(t, dir, "bin.dat", "needle\x00")
	var out bytes.Buffer
	if err := Search(context.Background(), dir, Query{Text: "needle"}, &out); err != nil {
		t.Fatal(err)
	}
	if got := hits(t, out.Bytes()); !slices.Equal(got, want) {
		t.Fatalf("hits %v, want %v", got, want)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Search(ctx, dir, Query{Text: "needle"}, io.Discard); err == nil {
		t.Fatal("a cancelled search ended without its error")
	}
}

// A search looked only at the first 50,000 files the command box lists, so in
// a larger checkout it said nothing of the files after them.
func TestSearchLooksPastTheNamesListed(t *testing.T) {
	defer func(n int) { maxListed = n }(maxListed)
	maxListed = 2
	for _, inGit := range []bool{false, true} {
		dir := t.TempDir()
		if inGit {
			git(t, dir, "init", "-q")
		}
		for _, name := range []string{"a", "b", "c", "d"} {
			put(t, dir, name, name+"\n")
		}
		put(t, dir, "e", "needle\n")
		names, err := Names(context.Background(), dir)
		if err != nil || !names.Truncated {
			t.Fatalf("git %v: names %v %v", inGit, names, err)
		}
		var out bytes.Buffer
		if err := Search(context.Background(), dir, Query{Text: "needle"}, &out); err != nil {
			t.Fatal(err)
		}
		if got := hits(t, out.Bytes()); !slices.Equal(got, []string{"e:1:1"}) {
			t.Errorf("git %v: hits %v", inGit, got)
		}
	}
}

func TestSearchByPatternAndWholeWord(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a.go", "func Run() {}\nrunner := f(x)\nrun_it()\nRUN\n")
	find := func(q Query) ([]string, error) {
		var out bytes.Buffer
		err := Search(context.Background(), dir, q, &out)
		return hits(t, out.Bytes()), err
	}
	for _, c := range []struct {
		q    Query
		want []string
	}{
		{Query{Text: "run"}, []string{"a.go:1:6", "a.go:2:1", "a.go:3:1", "a.go:4:1"}},
		{Query{Text: "run", WholeWord: true}, []string{"a.go:1:6", "a.go:4:1"}},
		{Query{Text: "run", WholeWord: true, CaseSensitive: true}, nil},
		{Query{Text: "f(", WholeWord: true}, []string{"a.go:2:11"}},
		{Query{Text: `^r\w+`, Regex: true}, []string{"a.go:2:1", "a.go:3:1", "a.go:4:1"}},
		{Query{Text: `r\w{2}`, Regex: true, WholeWord: true, CaseSensitive: true}, nil}, // run_it is one word
		{Query{Text: `r\w+`, Regex: true, WholeWord: true, CaseSensitive: true}, []string{"a.go:2:1", "a.go:3:1"}},
		{Query{Text: "f(x)"}, []string{"a.go:2:11"}}, // a literal is not a pattern
		// A pattern that matches no text in places, though not in empty text,
		// hit every line that has a word, at no text.
		{Query{Text: `\b`, Regex: true}, nil},
		{Query{Text: `x|\b`, Regex: true}, []string{"a.go:2:13"}},
	} {
		got, err := find(c.q)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v %v, want %v", c.q, got, err, c.want)
		}
	}
	for _, q := range []Query{{Text: "f(", Regex: true}, {Text: "x*", Regex: true}} {
		if _, err := find(q); err == nil {
			t.Errorf("%+v: no error", q)
		} else {
			wantCode(t, err, proto.CodeInvalid)
		}
	}
	// The reason is about the pattern as typed, in words, without the
	// search's own wrapping, such as (?i)(?:, around it.
	for text, want := range map[string]string{
		"f(":      "the pattern is not valid: a ( has no ) to close it",
		"f)":      "the pattern is not valid: a ) has no ( before it",
		"[ab":     "the pattern is not valid: a [ has no ] to close it",
		"*run":    `the pattern is not valid: * has nothing before it to repeat; write \* to find the character itself`,
		`\k`:      `the pattern is not valid: \k is not an escape the search knows`,
		"[z-a]":   "the pattern is not valid: the range z-a runs backwards",
		"(?=run)": "the pattern is not valid: (?= is not supported: the search has no lookahead, lookbehind or backreferences",
	} {
		_, err := find(Query{Text: text, Regex: true})
		if e := (*proto.Error)(nil); !errors.As(err, &e) || e.Message != want {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}

func TestAFileMaskChoosesTheFilesSearched(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, p := range []string{"main.go", "cmd/run/run.go", "cmd/run/run_test.go", "vendor/x/x.go", "web/App.TSX", "README.md"} {
		put(t, dir, p, "needle\n")
	}
	for _, c := range []struct {
		mask string
		want []string
	}{
		{"", []string{"README.md", "cmd/run/run.go", "cmd/run/run_test.go", "main.go", "vendor/x/x.go", "web/App.TSX"}},
		{"*.go", []string{"cmd/run/run.go", "cmd/run/run_test.go", "main.go", "vendor/x/x.go"}},
		{"*.go, !*_test.go, !vendor/", []string{"cmd/run/run.go", "main.go"}},
		{"!vendor/**, !*.go", []string{"README.md", "web/App.TSX"}},
		{"*.tsx, *.md", []string{"README.md", "web/App.TSX"}},
		{"cmd/**/*.go", []string{"cmd/run/run.go", "cmd/run/run_test.go"}},
		{"cmd/*.go", nil},
		{"/main.go", []string{"main.go"}},
		{"ma?n.go", []string{"main.go"}},
		{" , ", []string{"README.md", "cmd/run/run.go", "cmd/run/run_test.go", "main.go", "vendor/x/x.go", "web/App.TSX"}},
	} {
		var out bytes.Buffer
		if err := Search(context.Background(), dir, Query{Text: "needle", Mask: c.mask}, &out); err != nil {
			t.Fatalf("%q: %v", c.mask, err)
		}
		var got []string
		for _, h := range hits(t, out.Bytes()) {
			got = append(got, strings.TrimSuffix(h, ":1:1"))
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.mask, got, c.want)
		}
	}
	// A replace previews only the files the mask takes.
	p, err := PreviewReplace(context.Background(), dir, Replacement{Query: Query{Text: "needle", Mask: "README.md"}, With: "pin"})
	if err != nil || len(p.Files) != 1 || p.Files[0].Path != "README.md" {
		t.Errorf("preview %+v %v", p.Files, err)
	}
	for _, mask := range []string{strings.Repeat("a,", proto.MaxMaskGlobs) + "b", strings.Repeat("a", proto.MaxMaskBytes+1)} {
		if err := Search(context.Background(), dir, Query{Text: "needle", Mask: mask}, io.Discard); err == nil {
			t.Errorf("a mask of %d bytes was taken", len(mask))
		} else {
			wantCode(t, err, proto.CodeInvalid)
		}
	}
}

type cancelling struct {
	n      int
	cancel context.CancelFunc
}

func (c *cancelling) Write(p []byte) (int, error) {
	c.n++
	c.cancel()
	return len(p), nil
}

func TestSearchStopsAtTheCapAndOnCancel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir() // not a git folder
	put(t, dir, "a", strings.Repeat("needle\n", proto.MaxSearchResults+5))
	put(t, dir, "b", "needle\n")
	put(t, dir, "node_modules/c", "needle\n")
	var out bytes.Buffer
	if err := Search(context.Background(), dir, Query{Text: "needle"}, &out); err != nil {
		t.Fatal(err)
	}
	if n := len(hits(t, out.Bytes())); n != proto.MaxSearchResults {
		t.Errorf("%d hits", n)
	}
	put(t, dir, "a", "needle\n")
	ctx, cancel := context.WithCancel(context.Background())
	w := &cancelling{cancel: cancel}
	if err := Search(ctx, dir, Query{Text: "needle"}, w); !errors.Is(err, context.Canceled) || w.n != 1 {
		t.Errorf("after cancel: %v, %d hits", err, w.n)
	}
}

func TestWatchReportsOnlyFoldersSeen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a.txt", "a")
	put(t, dir, "seen/b.txt", "b")
	put(t, dir, "unseen/c.txt", "c")
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	c := proto.CheckoutParams{ProjectID: "p"}
	w.Watch(c, dir, context.Background())
	w.Seen(c, "seen")
	w.Poll()
	if len(got) != 0 {
		t.Fatalf("nothing changed, got %v", got)
	}
	put(t, dir, "a.txt", "changed")
	put(t, dir, "seen/new.txt", "n")
	put(t, dir, "unseen/c.txt", "changed")
	if err := os.Remove(filepath.Join(dir, "seen", "b.txt")); err != nil {
		t.Fatal(err)
	}
	w.Poll()
	slices.Sort(got)
	if want := []string{"a.txt", "seen/b.txt", "seen/new.txt"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if d := w.Dirs(); len(d) != 1 || d[0] != dir {
		t.Errorf("dirs %v", d)
	}
	got = nil
	w.Forget("p")
	if d := w.Dirs(); len(d) != 0 {
		t.Errorf("dirs after closing %v", d)
	}
	put(t, dir, "a.txt", "again, longer")
	w.Poll()
	if len(got) != 0 {
		t.Errorf("after closing: %v", got)
	}
}

// A folder of more entries than a listing shows, such as node_modules or a
// cache, is not read and every entry looked at once a second: it is watched
// by its own time, and a file added or removed there reports the folder.
func TestAHugeFolderIsWatchedByItsOwnTime(t *testing.T) {
	defer func(n int) { maxWatchedEntries = n }(maxWatchedEntries)
	maxWatchedEntries = 10
	dir := t.TempDir()
	for i := range 20 {
		put(t, dir, fmt.Sprintf("big/%02d.txt", i), "x")
	}
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	c := proto.CheckoutParams{ProjectID: "p"}
	w.Watch(c, dir, context.Background())
	w.Seen(c, "big")
	if n := len(w.trees[c].folders["big"]); n > 1 {
		t.Fatalf("a folder of 20 entries is kept as %d", n)
	}
	w.Poll()
	if len(got) != 0 {
		t.Fatalf("nothing changed, got %v", got)
	}
	// The folder's time moves on most systems within its own resolution.
	time.Sleep(20 * time.Millisecond)
	put(t, dir, "big/new.txt", "n")
	w.Poll()
	if !slices.Equal(got, []string{"big"}) {
		t.Errorf("a file added to the big folder reported %v", got)
	}
}

// A worktree removed through vcs.worktrees.remove stayed in the watcher until
// its project was closed.
// files.changed goes to every client of the checkout, watching devices
// included, so a folder inside git's own is never watched, even after the
// owner lists it: its file names (refs, branches) would reach them.
func TestWatchNeverReportsInsideGit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, ".git/refs/heads/main", "1")
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	c := proto.CheckoutParams{ProjectID: "p"}
	w.Watch(c, dir, context.Background())
	w.Seen(c, ".git/refs/heads")
	put(t, dir, ".git/refs/heads/secret-branch", "2")
	w.Poll()
	for _, p := range got {
		if strings.HasPrefix(p, ".git/") {
			t.Errorf("reported %s", p)
		}
	}
}

func TestWatchDropsACheckoutWhoseFolderIsGone(t *testing.T) {
	t.Parallel()
	tree := filepath.Join(t.TempDir(), "tree")
	put(t, tree, "a.txt", "a")
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	c := proto.CheckoutParams{ProjectID: "p", Checkout: tree}
	w.Watch(c, tree, context.Background())
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	for range goneAfter {
		w.Poll()
	}
	if !slices.Equal(got, []string{""}) {
		t.Errorf("the gone folder was not reported once: %q", got)
	}
	w.mu.Lock()
	n := len(w.trees)
	w.mu.Unlock()
	if n != 0 {
		t.Error("the gone checkout is still watched")
	}
}

// A worktree removed and made again at the same path within a few polls was
// dropped at the first, and a client still showing it heard nothing more.
func TestWatchKeepsACheckoutThatComesBack(t *testing.T) {
	t.Parallel()
	tree := filepath.Join(t.TempDir(), "tree")
	put(t, tree, "a.txt", "a")
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	c := proto.CheckoutParams{ProjectID: "p", Checkout: tree}
	w.Watch(c, tree, context.Background())
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	w.Poll()
	w.Poll()
	put(t, tree, "b.txt", "b")
	w.Poll()
	if !slices.Equal(got, []string{"", ""}) {
		t.Fatalf("the folder going and coming back: %q", got)
	}
	got = nil
	put(t, tree, "c.txt", "c")
	w.Poll()
	if !slices.Equal(got, []string{"c.txt"}) {
		t.Errorf("a file added after it came back: %q", got)
	}
}

// A poll asks whether a folder leads into the state directory only for what
// is new or of another kind, and asks about everything again once
// recheckEvery has passed.
func TestWatchAsksAboutTheStateDirectoryOnlyForWhatIsNew(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"a/x", "b/x", "c/x"} {
		put(t, dir, f, "x")
	}
	var asked []string
	isProtected = func(p string) bool { asked = append(asked, filepath.Base(p)); return Protected(p) }
	t.Cleanup(func() { isProtected = Protected })
	w := NewWatcher(func(proto.FilesChanged) {})
	w.Watch(proto.CheckoutParams{ProjectID: "p"}, dir, context.Background())
	w.Poll()
	asked = nil
	put(t, dir, "d/x", "x")
	put(t, dir, "a/y", "y")
	w.Poll()
	if !slices.Equal(asked, []string{"d"}) {
		t.Errorf("asked about %v, want only the new folder", asked)
	}
	asked = nil
	w.recheck = 0
	w.Poll()
	slices.Sort(asked)
	asked = slices.Compact(asked)
	want := []string{"a", "b", "c", "d", filepath.Base(dir)}
	slices.Sort(want)
	if !slices.Equal(asked, want) {
		t.Errorf("a recheck asked about %v, want %v", asked, want)
	}
}

// A checkout no client holds is not polled, and what changed meanwhile is
// reported once one holds it again.
func TestWatchPollsOnlyWhileAClientHoldsIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a.txt", "a")
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	c := proto.CheckoutParams{ProjectID: "p"}
	first, gone := context.WithCancel(context.Background())
	w.Watch(c, dir, first)
	gone()
	put(t, dir, "a.txt", "changed")
	until := time.Now().Add(5 * time.Second)
	for {
		w.mu.Lock()
		held := len(w.trees[c].holders)
		w.mu.Unlock()
		if held == 0 || time.Now().After(until) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	w.Poll()
	if len(got) != 0 || len(w.Dirs()) != 1 {
		t.Fatalf("polled with no client: %v, dirs %v", got, w.Dirs())
	}
	w.Watch(c, dir, context.Background())
	w.Poll()
	if !slices.Equal(got, []string{"a.txt"}) {
		t.Errorf("after a client came back: %v", got)
	}
}

// Folder resolves a folder of the checkout, and refuses one outside it, git's
// own, a file, and one that is not there.
func TestFolderStaysInsideTheCheckout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "app/main.go", "x")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"": dir, "app": filepath.Join(dir, "app")} {
		if got, err := Folder(dir, p); err != nil || filepath.Clean(got) != filepath.Clean(want) {
			t.Errorf("%q: %q %v", p, got, err)
		}
	}
	for _, p := range []string{"..", "../x", ".git", "app/main.go", "nope"} {
		if got, err := Folder(dir, p); err == nil {
			t.Errorf("%q gave %q", p, got)
		}
	}
}

// A run's folder reached through a link is held to the same rules: a link out
// of the checkout, a link into git's folder, an absolute path and git's folder
// in other letter case are refused, and a link to a folder inside is fine.
func TestFolderFollowsLinksOnlyInside(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	outside := t.TempDir()
	put(t, dir, "app/main.go", "x")
	if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	linkDir(t, outside, filepath.Join(dir, "out"))
	linkDir(t, filepath.Join(dir, ".git"), filepath.Join(dir, "g"))
	linkDir(t, filepath.Join(dir, "app"), filepath.Join(dir, "in"))
	for _, p := range []string{"out", "g", "g/hooks", outside, filepath.ToSlash(outside), ".GIT/hooks", "app/../../x"} {
		if got, err := Folder(dir, p); err == nil {
			t.Errorf("%q gave %q", p, got)
		}
	}
	if got, err := Folder(dir, "in"); err != nil || !strings.HasSuffix(filepath.ToSlash(got), "/app") {
		t.Errorf("a link inside: %q %v", got, err)
	}
}

// pollHeld starts a poll that waits, when it asks whether folder leads into
// the state directory, until the returned func is called, which then waits
// for the poll to end. Every poll asks, as recheck is 0.
func pollHeld(t *testing.T, w *Watcher, folder string) (finish func()) {
	t.Helper()
	w.recheck = 0
	reading, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	isProtected = func(p string) bool {
		if filepath.Base(p) == folder {
			once.Do(func() { close(reading); <-release })
		}
		return Protected(p)
	}
	polled := make(chan struct{})
	var released sync.Once
	finish = func() {
		released.Do(func() { close(release) })
		<-polled
		isProtected = Protected
	}
	t.Cleanup(finish)
	go func() { w.Poll(); close(polled) }()
	<-reading
	return finish
}

// A poll reads folders without the watcher's lock, so a listing, which adds
// its folder, does not wait for it: a poll of 400 folders took 112 ms. A
// folder added meanwhile is kept, and the poll's own result is applied.
func TestAListingDoesNotWaitForAPoll(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "slow/a.txt", "a")
	put(t, dir, "quick/b.txt", "b")
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	c := proto.CheckoutParams{ProjectID: "p"}
	w.Watch(c, dir, context.Background())
	w.Seen(c, "slow")
	put(t, dir, "slow/new.txt", "n")
	finish := pollHeld(t, w, "slow")

	seen := make(chan struct{})
	go func() { w.Seen(c, "quick"); close(seen) }()
	select {
	case <-seen:
	case <-time.After(5 * time.Second):
		t.Fatal("the listing waited for the poll")
	}
	finish()
	if want := []string{"slow/new.txt"}; !slices.Equal(got, want) {
		t.Errorf("the poll reported %v, want %v", got, want)
	}
	put(t, dir, "quick/c.txt", "c")
	got = nil
	w.Poll()
	if want := []string{"quick/c.txt"}; !slices.Equal(got, want) {
		t.Errorf("the folder added meanwhile reported %v, want %v", got, want)
	}
}

// A project closed while a poll reads its folders is not reported on.
func TestAPollDoesNotReportAProjectClosedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "slow/a.txt", "a")
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	c := proto.CheckoutParams{ProjectID: "p"}
	w.Watch(c, dir, context.Background())
	w.Seen(c, "slow")
	put(t, dir, "slow/new.txt", "n")
	finish := pollHeld(t, w, "slow")
	w.Forget("p")
	finish()
	if len(got) != 0 {
		t.Errorf("reported %v", got)
	}
}

// What the watcher reports reaches those it was asked to tell too, such as
// the language servers, after the clients.
func TestTheWatcherTellsItsOtherListeners(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a.go", "a")
	var order []string
	w := NewWatcher(func(e proto.FilesChanged) { order = append(order, "clients "+strings.Join(e.Paths, ",")) })
	w.Also(func(e proto.FilesChanged) { order = append(order, "servers "+strings.Join(e.Paths, ",")) })
	c := proto.CheckoutParams{ProjectID: "p"}
	w.Watch(c, dir, context.Background())
	w.Poll()
	put(t, dir, "a.go", "changed")
	w.Poll()
	if want := []string{"clients a.go", "servers a.go"}; !slices.Equal(order, want) {
		t.Fatalf("told %v, want %v", order, want)
	}
}

// A folder's name may hold what a screen hides, a bidi override that makes
// invoice<U+202E>gpj.exe read as invoice.exe.jpg say; a project opened from it is
// named without it, as a project renamed to such a name is refused.
func TestAProjectNamedForItsFolderHoldsNothingHidden(t *testing.T) {
	p, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]string{"invoice‮gpj.exe": "invoicegpj.exe", "⁦⁩": "Project"} {
		dir := filepath.Join(t.TempDir(), folder)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		x, err := p.Open(dir)
		if err != nil || x.Name != want {
			t.Errorf("%q: named %q, %v", folder, x.Name, err)
		}
	}
}

// A whole word stands apart from the letters of any script: \b knows only
// ASCII's, so a whole-word "über" was found in "Hinüber", "test" in "testé"
// and "café" in "cafés". A letter written with a combining accent is one
// letter too.
func TestAWholeWordIsWholeInAnyScript(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "u.txt", "Hinüber über\ntesté test\ncafés café.\ncafés\n")
	for _, c := range []struct {
		q    Query
		want []string
	}{
		{Query{Text: "über", WholeWord: true}, []string{"u.txt:1:9"}},
		{Query{Text: "test", WholeWord: true}, []string{"u.txt:2:7"}},
		{Query{Text: "café", WholeWord: true}, []string{"u.txt:3:7"}},
		{Query{Text: "cafe", WholeWord: true}, nil},
		// The group is of the match taken, not of the first, which was refused.
		{Query{Text: `(t)(\w+)`, Regex: true, WholeWord: true, Group: 2}, []string{"u.txt:2:8"}},
	} {
		var out bytes.Buffer
		err := Search(context.Background(), dir, c.q, &out)
		if got := hits(t, out.Bytes()); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v %v, want %v", c.q, got, err, c.want)
		}
	}
}
