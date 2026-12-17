package vcs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

const shelfProject = "p1"

func shelfList(t *testing.T, store ShelfStore, repo string) []proto.Shelf {
	t.Helper()
	l, err := Shelves(store, shelfProject, repo)
	if err != nil {
		t.Fatal(err)
	}
	return l.Shelves
}

// numbered is n lines, "line 1" to "line n", with line i as text where one
// is given.
func numbered(n int, swap map[int]string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if s, ok := swap[i]; ok {
			b.WriteString(s + "\n")
		} else {
			b.WriteString("line " + string(rune('0'+i/10)) + string(rune('0'+i%10)) + "\n")
		}
	}
	return b.String()
}

// Whole files, untracked ones too, and single hunks go on a shelf, come out
// of the working tree, and come back as they were.
func TestShelveAndUnshelveFilesAndHunks(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "big.txt", numbered(30, nil))
	commitAll(t, work, "big")
	store := OpenShelves(t.TempDir())
	write(t, work, "a.txt", "two\n")
	git(t, work, "add", "a.txt") // staged: a whole file goes from the last commit
	write(t, work, "new file.txt", "fresh\nno newline")
	write(t, work, "big.txt", numbered(30, map[int]string{2: "early", 28: "late"}))
	diff, err := Diff(ctx, work, "big.txt", Unstaged)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Shelve(ctx, work, store, shelfProject, "", proto.ShelveParams{
		CheckoutParams: proto.CheckoutParams{ProjectID: shelfProject}, Name: "  Try later ",
		Paths: []string{"a.txt", "new file.txt"},
		Hunks: []proto.ShelfHunk{{Path: "big.txt", Hunk: 1, Version: diff.Version}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "Try later" || !slices.Equal(s.Files, []string{"a.txt", "big.txt", "new file.txt"}) {
		t.Fatalf("shelf %+v", s)
	}
	// Reverted: the files as the last commit has them, the other hunk kept.
	if read(t, work, "a.txt") != "one\n" || read(t, work, "new file.txt") != "missing" || read(t, work, "big.txt") != numbered(30, map[int]string{2: "early"}) {
		t.Fatalf("not reverted: %q %q %q", read(t, work, "a.txt"), read(t, work, "new file.txt"), read(t, work, "big.txt"))
	}
	wantStatus(t, work, ".M big.txt")
	list := shelfList(t, store, "")
	if len(list) != 1 || list[0].ID != s.ID || list[0].Date == "" {
		t.Fatalf("list %+v", list)
	}
	shown, err := ShelfDiff(store, shelfProject, "", s.ID)
	if err != nil || !strings.Contains(shown.Diff, "+late") || !strings.Contains(shown.Diff, "+++ b/new file.txt") || strings.Contains(shown.Diff, "+early") {
		t.Fatalf("diff %q %v", shown.Diff, err)
	}
	res, err := Unshelve(ctx, work, store, shelfProject, "", s.ID)
	if err != nil || len(res.Failed) != 0 {
		t.Fatal(res, err)
	}
	if read(t, work, "a.txt") != "two\n" || read(t, work, "new file.txt") != "fresh\nno newline" || read(t, work, "big.txt") != numbered(30, map[int]string{2: "early", 28: "late"}) {
		t.Fatalf("not back: %q %q %q", read(t, work, "a.txt"), read(t, work, "new file.txt"), read(t, work, "big.txt"))
	}
	if len(shelfList(t, store, "")) != 0 {
		t.Error("a shelf that applied was kept")
	}
}

// A shelf that conflicts with what was committed since is merged three
// ways, its conflicts marked, and kept; one that cannot be merged at all
// changes nothing.
func TestUnshelveKeepsTheShelfOnConflict(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	store := OpenShelves(t.TempDir())
	at := proto.CheckoutParams{ProjectID: shelfProject}
	write(t, work, "a.txt", "mine\n")
	s, err := Shelve(ctx, work, store, shelfProject, "", proto.ShelveParams{CheckoutParams: at, Name: "mine", Paths: []string{"a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, work, "a.txt", "theirs\n")
	commitAll(t, work, "theirs")
	res, err := Unshelve(ctx, work, store, shelfProject, "", s.ID)
	if err != nil || !slices.Equal(res.Failed, []string{"a.txt"}) {
		t.Fatal(res, err)
	}
	if text := read(t, work, "a.txt"); !strings.Contains(text, "<<<<<<<") || !strings.Contains(text, "mine") {
		t.Errorf("conflict not marked: %q", text)
	}
	if len(shelfList(t, store, "")) != 1 {
		t.Error("the shelf went despite the conflict")
	}
	git(t, work, "reset", "-q", "--hard")

	write(t, work, "n.txt", "shelved\n")
	n, err := Shelve(ctx, work, store, shelfProject, "", proto.ShelveParams{CheckoutParams: at, Name: "new", Paths: []string{"n.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, work, "n.txt", "made again\n")
	res, err = Unshelve(ctx, work, store, shelfProject, "", n.ID)
	if err != nil || !slices.Equal(res.Failed, []string{"n.txt"}) {
		t.Fatal(res, err)
	}
	if read(t, work, "n.txt") != "made again\n" || len(shelfList(t, store, "")) != 2 {
		t.Error("a shelf that could not merge changed the file or went")
	}
}

// What cannot be shelved is refused before anything changes.
func TestShelveRefusals(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	store := OpenShelves(t.TempDir())
	at := proto.CheckoutParams{ProjectID: shelfProject}
	shelve := func(p proto.ShelveParams) error {
		p.CheckoutParams = at
		_, err := Shelve(ctx, work, store, shelfProject, "", p)
		return err
	}
	write(t, work, "a.txt", "two\n")
	code(t, shelve(proto.ShelveParams{Name: " ", Paths: []string{"a.txt"}}), proto.CodeInvalid)
	code(t, shelve(proto.ShelveParams{Name: "two\nlines", Paths: []string{"a.txt"}}), proto.CodeInvalid)
	code(t, shelve(proto.ShelveParams{Name: "none"}), proto.CodeInvalid)
	code(t, shelve(proto.ShelveParams{Name: "x", Paths: []string{"../a.txt"}}), proto.CodeInvalid)
	code(t, shelve(proto.ShelveParams{Name: "x", Hunks: []proto.ShelfHunk{{Path: "a.txt", Hunk: 0, Version: "old"}}}), proto.CodeConflict)
	write(t, work, "b.bin", "\x00\x01")
	code(t, shelve(proto.ShelveParams{Name: "x", Paths: []string{"b.bin"}}), proto.CodeInvalid)
	if read(t, work, "a.txt") != "two\n" || len(shelfList(t, store, "")) != 0 {
		t.Error("a refused shelve changed something")
	}
	// Ids are checked before they name a file.
	if _, err := store.Get(shelfProject, "", "../x"); apitest.CodeOf(err) != proto.CodeNotFound {
		t.Errorf("a climbing id: %v", err)
	}
	if _, err := store.List("../p", ""); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Errorf("a climbing project: %v", err)
	}
}

// A file reached through a link (a junction on Windows, which git lists the
// files behind as untracked) is not read onto a shelf.
func TestShelveDoesNotReadThroughALink(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	outside := t.TempDir()
	write(t, outside, "secret.txt", "outside\n")
	linkFolder(t, filepath.Join(work, "lnk"), outside)
	store := OpenShelves(t.TempDir())
	_, err := Shelve(ctx, work, store, shelfProject, "", proto.ShelveParams{
		CheckoutParams: proto.CheckoutParams{ProjectID: shelfProject}, Name: "x", Paths: []string{"lnk/secret.txt"},
	})
	code(t, err, proto.CodeInvalid)
	if l := shelfList(t, store, ""); len(l) != 0 {
		t.Errorf("a file behind a link was shelved: %+v", l)
	}
	if read(t, outside, "secret.txt") != "outside\n" {
		t.Error("the file behind the link changed")
	}
}

// A folder swapped for a link since a shelf was made is not written through.
func TestUnshelveDoesNotWriteThroughALink(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	store := OpenShelves(t.TempDir())
	write(t, work, "sub/a.txt", "new\n")
	s, err := Shelve(ctx, work, store, shelfProject, "", proto.ShelveParams{
		CheckoutParams: proto.CheckoutParams{ProjectID: shelfProject}, Name: "x", Paths: []string{"sub/a.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(work, "sub")); err == nil {
		t.Fatal("the shelved file's new folder was left")
	}
	outside := t.TempDir()
	linkFolder(t, filepath.Join(work, "sub"), outside)
	_, err = Unshelve(ctx, work, store, shelfProject, "", s.ID)
	code(t, err, proto.CodeInvalid)
	if _, err := os.Stat(filepath.Join(outside, "a.txt")); err == nil {
		t.Fatal("unshelving wrote through a link")
	}
	if len(shelfList(t, store, "")) != 1 {
		t.Error("a refused unshelve dropped the shelf")
	}
}

// Repositories whose names differ in more than letter case keep apart
// shelves, on a file system that ignores case too.
func TestShelvesOfReposNamedAlikeButForCaseStayApart(t *testing.T) {
	t.Parallel()
	store := OpenShelves(t.TempDir())
	// Their names in base64, "YWFh" and "YWFH", differ only in case.
	for _, repo := range []string{"aaa", "aaG"} {
		if err := store.Put(shelfProject, repo, Shelved{Shelf: proto.Shelf{ID: "s-" + strings.ToLower(repo[2:]), Name: repo, Date: "2026-12-11T00:00:00Z", Files: []string{"a"}}, Patch: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, repo := range []string{"aaa", "aaG"} {
		if l := shelfList(t, store, repo); len(l) != 1 || l[0].Name != repo {
			t.Errorf("%s has %+v", repo, l)
		}
	}
	got, err := store.Repos(shelfProject)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"aaG", "aaa"}) {
		t.Errorf("repos %q", got)
	}
}

// Each repository of a project has its own shelves, kept under the store's
// folder whatever its path, and a project no longer kept takes them along.
func TestShelvesArePerRepository(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	store := OpenShelves(state)
	for _, repo := range []string{"", "lib", "../../out"} {
		if err := store.Put(shelfProject, repo, Shelved{Shelf: proto.Shelf{ID: "s1", Name: repo, Date: "2026-12-11T00:00:00Z", Files: []string{"a"}}, Patch: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if l := shelfList(t, store, "lib"); len(l) != 1 || l[0].Name != "lib" {
		t.Fatalf("lib %+v", l)
	}
	err := filepath.WalkDir(state, func(path string, _ os.DirEntry, err error) error {
		if rel, _ := filepath.Rel(filepath.Join(state, "shelf"), path); err == nil && path != state && !filepath.IsLocal(rel) {
			t.Errorf("a shelf outside the store: %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	store.Forget(shelfProject)
	if len(shelfList(t, store, "")) != 0 || len(shelfList(t, store, "lib")) != 0 {
		t.Error("a forgotten project's shelves were kept")
	}
}

// In a checkout that is a subfolder of its repository, paths are the
// checkout's.
func TestShelveInASubfolder(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "sub/s.txt", "one\n")
	commitAll(t, work, "sub")
	sub := filepath.Join(work, "sub")
	store := OpenShelves(t.TempDir())
	write(t, work, "sub/s.txt", "mine\n")
	s, err := Shelve(ctx, sub, store, shelfProject, "", proto.ShelveParams{CheckoutParams: proto.CheckoutParams{ProjectID: shelfProject}, Name: "sub", Paths: []string{"s.txt"}})
	if err != nil || read(t, work, "sub/s.txt") != "one\n" {
		t.Fatal(err, read(t, work, "sub/s.txt"))
	}
	if res, err := Unshelve(ctx, sub, store, shelfProject, "", s.ID); err != nil || len(res.Failed) != 0 || read(t, work, "sub/s.txt") != "mine\n" {
		t.Fatal(res, err, read(t, work, "sub/s.txt"))
	}
}

// The methods are an Owner's, as the stash's are, and what they change is
// kept in local history first.
func TestShelfMethodsAreAnOwnersAndKeepFilesFirst(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	srv := api.New(api.Options{})
	h := &gitHistory{before: map[string]string{}}
	RegisterShelf(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, h, OpenShelves(t.TempDir()))
	at := proto.CheckoutParams{ProjectID: shelfProject}
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	if e := watch.Call("vcs.shelves", at, &proto.ShelfList{}); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("a watcher listed shelves: %v", e)
	}
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	write(t, work, "a.txt", "two\n")
	var s proto.Shelf
	if e := owner.Call("vcs.shelve", proto.ShelveParams{CheckoutParams: at, Name: "x", Paths: []string{"a.txt"}}, &s); e != nil {
		t.Fatal(e)
	}
	if h.before["a.txt"] != "two\n" {
		t.Errorf("not kept first: %v", h.before)
	}
	var list proto.ShelfList
	if e := owner.Call("vcs.shelves", at, &list); e != nil || len(list.Shelves) != 1 {
		t.Fatal(list, e)
	}
	if e := owner.Call("vcs.shelfDrop", proto.ShelfIDParams{CheckoutParams: at, ID: s.ID}, &proto.Empty{}); e != nil {
		t.Fatal(e)
	}
	if e := owner.Call("vcs.unshelve", proto.ShelfIDParams{CheckoutParams: at, ID: s.ID}, &proto.UnshelveResult{}); e == nil || e.Code != proto.CodeNotFound {
		t.Errorf("a dropped shelf: %v", e)
	}
}

// A folder of repositories keeps each one's shelves apart, and a
// repository's worktrees share its shelves.
func TestShelvesFollowTheRepository(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, r := range []string{"app", "lib"} {
		dir := filepath.Join(root, r)
		git(t, root, "init", "-q", "--initial-branch=main", r)
		setup(t, dir)
		write(t, dir, "a.txt", "one\n")
		commitAll(t, dir, "first")
	}
	tree := filepath.Join(t.TempDir(), "tree")
	git(t, filepath.Join(root, "lib"), "worktree", "add", "-q", "-b", "side", tree)
	resolve := func(p proto.CheckoutParams) (string, error) { return root, nil }
	for dir, want := range map[string]string{filepath.Join(root, "app"): "app", filepath.Join(root, "lib"): "lib", tree: "lib"} {
		if got, err := shelfRepo(resolve, proto.CheckoutParams{ProjectID: shelfProject}, dir); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", dir, got, err, want)
		}
	}
}

// A shelf brought back onto a file that changed since, by a commit or by
// edits not staged, is merged three ways with what the file holds now. A
// clean merge drops the shelf and leaves the index as it was; a conflict is
// marked in the file and held in the index as any conflict is. git's own
// three-way apply refuses a file whose edits are not staged, and stages what
// it merges, so the edits were never merged and a clean merge was staged and
// its shelf kept.
func TestUnshelveMergesWithWhatChangedSince(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		commit   bool   // whether the change since is committed or left unstaged
		line     int    // the line changed since; the shelf changes line 6
		want     string // a.txt after
		conflict bool
	}{
		{name: "committed", commit: true, line: 4, want: numbered(9, map[int]string{4: "since", 6: "shelved"})},
		{name: "not staged", line: 4, want: numbered(9, map[int]string{4: "since", 6: "shelved"})},
		{name: "not staged, the same line", line: 6, conflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, _ := repos(t)
			write(t, work, "a.txt", numbered(9, nil))
			commitAll(t, work, "nine")
			store := OpenShelves(t.TempDir())
			write(t, work, "a.txt", numbered(9, map[int]string{6: "shelved"}))
			s, err := Shelve(ctx, work, store, shelfProject, "", proto.ShelveParams{CheckoutParams: proto.CheckoutParams{ProjectID: shelfProject}, Name: "six", Paths: []string{"a.txt"}})
			if err != nil {
				t.Fatal(err)
			}
			write(t, work, "a.txt", numbered(9, map[int]string{tc.line: "since"}))
			if tc.commit {
				commitAll(t, work, "since")
			}
			res, err := Unshelve(ctx, work, store, shelfProject, "", s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.conflict {
				text := read(t, work, "a.txt")
				if !slices.Equal(res.Failed, []string{"a.txt"}) || !strings.Contains(text, "<<<<<<<") || !strings.Contains(text, "since") || !strings.Contains(text, "shelved") {
					t.Fatalf("%+v %q", res, text)
				}
				if c, ok := find(status(t, work).Changes, "a.txt"); !ok || !c.Conflict {
					t.Errorf("the conflict is not in the index: %+v", c)
				}
				if len(shelfList(t, store, "")) != 1 {
					t.Error("the shelf went despite the conflict")
				}
				return
			}
			if len(res.Failed) != 0 || read(t, work, "a.txt") != tc.want {
				t.Fatalf("%+v %q", res, read(t, work, "a.txt"))
			}
			wantStatus(t, work, ".M a.txt")
			if len(shelfList(t, store, "")) != 0 {
				t.Error("a shelf that merged cleanly was kept")
			}
		})
	}
}

// A repository renamed in the project folder keeps its shelves: they are
// kept under its old path, and the first shelf call in the renamed one takes
// them, known by the repository's first commit. Another repository does not.
func TestShelvesFollowARenamedRepository(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, r := range []string{"app", "lib"} {
		dir := filepath.Join(root, r)
		git(t, root, "init", "-q", "--initial-branch=main", r)
		setup(t, dir)
		write(t, dir, "a.txt", r+"\n")
		commitAll(t, dir, "first")
	}
	srv := api.New(api.Options{})
	resolve := func(p proto.CheckoutParams) (string, error) {
		if p.Checkout != "" {
			return p.Checkout, nil
		}
		return root, nil
	}
	RegisterShelf(srv, resolve, &gitHistory{before: map[string]string{}}, OpenShelves(t.TempDir()))
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	at := func(repo string) proto.CheckoutParams {
		return proto.CheckoutParams{ProjectID: shelfProject, Checkout: filepath.Join(root, repo)}
	}
	list := func(repo string) []proto.Shelf {
		t.Helper()
		var l proto.ShelfList
		if e := owner.Call("vcs.shelves", at(repo), &l); e != nil {
			t.Fatal(e)
		}
		return l.Shelves
	}
	write(t, filepath.Join(root, "lib"), "a.txt", "changed\n")
	var s proto.Shelf
	if e := owner.Call("vcs.shelve", proto.ShelveParams{CheckoutParams: at("lib"), Name: "lib's", Paths: []string{"a.txt"}}, &s); e != nil {
		t.Fatal(e)
	}
	if err := os.Rename(filepath.Join(root, "lib"), filepath.Join(root, "libs")); err != nil {
		t.Fatal(err)
	}
	if l := list("app"); len(l) != 0 {
		t.Fatalf("app took lib's shelf: %+v", l)
	}
	if l := list("libs"); len(l) != 1 || l[0].ID != s.ID {
		t.Fatalf("the renamed repository's shelves: %+v", l)
	}
	var res proto.UnshelveResult
	if e := owner.Call("vcs.unshelve", proto.ShelfIDParams{CheckoutParams: at("libs"), ID: s.ID}, &res); e != nil || len(res.Failed) != 0 {
		t.Fatal(res, e)
	}
	if read(t, filepath.Join(root, "libs"), "a.txt") != "changed\n" {
		t.Error("the shelf did not come back")
	}
}

// A file's hash, read to see whether it was written while a shelf was made,
// takes little memory however large the file is: a checkout may hold one of
// gigabytes, and the host would run the computer out of memory reading it
// whole.
func TestShelveHashesALargeFileInPieces(t *testing.T) {
	dir := t.TempDir()
	bigFile(t, filepath.Join(dir, "big.bin"))
	var hashes map[string]string
	took := allocated(func() { hashes = fileHashes(dir, []string{"big.bin"}) })
	if hashes["big.bin"] == "" {
		t.Fatalf("no hash: %v", hashes)
	}
	if took > bigSize/16 {
		t.Errorf("hashing a %d MB file took %d MB", bigSize>>20, took>>20)
	}
}

// bigSize is the size of bigFile's file: large enough that reading it whole
// shows, and sparse, so it takes no disk.
const bigSize = 64 << 20

// bigFile makes a sparse file of bigSize bytes at path.
func bigFile(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(bigSize); err != nil {
		t.Fatal(err)
	}
}

// allocated is how many bytes do allocates, of this process's whole heap.
func allocated(do func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	do()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// What the hash tells apart: content, a file gone, and a link's target,
// which is read rather than followed.
func TestShelveHashesTellChangesApart(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "one")
	first := fileHashes(dir, []string{"a.txt", "gone.txt"})
	if first["gone.txt"] != "" || first["a.txt"] == "" {
		t.Fatalf("hashes %v", first)
	}
	if again := fileHashes(dir, []string{"a.txt"}); again["a.txt"] != first["a.txt"] {
		t.Error("the same file hashed differently")
	}
	write("a.txt", "two")
	if now := fileHashes(dir, []string{"a.txt"}); now["a.txt"] == first["a.txt"] {
		t.Error("a written file hashed the same")
	}
	if err := os.Symlink("a.txt", filepath.Join(dir, "link")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	link := fileHashes(dir, []string{"link"})["link"]
	write("a.txt", "three")
	if fileHashes(dir, []string{"link"})["link"] != link {
		t.Error("a link was followed: its target's content changed its hash")
	}
}

// A repository keeps no more shelves than it lists, so none is kept that can
// be neither seen nor dropped. Saving one it has again is still allowed.
func TestARepositoryKeepsNoMoreShelvesThanItLists(t *testing.T) {
	t.Parallel()
	store := OpenShelves(t.TempDir())
	shelf := func(i int) Shelved {
		return Shelved{Shelf: proto.Shelf{ID: fmt.Sprintf("s%03d", i), Date: "2026-12-17T00:00:00Z", Files: []string{"a"}}, Patch: "x"}
	}
	for i := range maxShelves {
		if err := store.Put(shelfProject, "", shelf(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Put(shelfProject, "", shelf(maxShelves)); apitest.CodeOf(err) != proto.CodeConflict {
		t.Fatalf("one past the most: %v", err)
	}
	if err := store.Put(shelfProject, "", shelf(0)); err != nil {
		t.Fatalf("saving one kept: %v", err)
	}
	if err := store.Drop(shelfProject, "", shelf(0).ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(shelfProject, "", shelf(maxShelves)); err != nil {
		t.Fatalf("after a drop: %v", err)
	}
	if n := len(shelfList(t, store, "")); n != maxShelves {
		t.Fatalf("listed %d", n)
	}
}
