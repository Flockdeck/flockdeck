package files

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A folder's copy holds its files and folders, but none of git's own.
func TestCopyAFolderLeavesGitOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "src/a.txt", "a")
	put(t, dir, "src/deep/b.txt", "b")
	put(t, dir, "src/inner/.git/config", "[core]")
	if err := os.Mkdir(filepath.Join(dir, "src", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Copy(dir, "src", "dst"); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, "dst/a.txt") != "a" || read(t, dir, "dst/deep/b.txt") != "b" {
		t.Error("the files were not copied")
	}
	if fi, err := os.Stat(filepath.Join(dir, "dst", "empty")); err != nil || !fi.IsDir() {
		t.Errorf("the empty folder was not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "dst", "inner", ".git")); !os.IsNotExist(err) {
		t.Errorf("git's folder was copied: %v", err)
	}
	if read(t, dir, "src/a.txt") != "a" {
		t.Error("the source changed")
	}
}

func TestCopyRefuses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a.txt", "a")
	put(t, dir, "taken.txt", "t")
	put(t, dir, "d/x.txt", "x")
	put(t, dir, ".git/config", "[core]")
	for _, c := range []struct {
		name, from, to string
		code           proto.Code
	}{
		{"over a file", "a.txt", "taken.txt", proto.CodeConflict},
		{"into itself", "d", "d/sub", proto.CodeInvalid},
		{"into git's folder", "a.txt", ".git/a.txt", proto.CodeInvalid},
		{"out of git's folder", ".git/config", "config", proto.CodeInvalid},
		{"out of the checkout", "a.txt", "../a.txt", proto.CodeInvalid},
		{"what is not there", "none", "b", proto.CodeNotFound},
	} {
		t.Run(c.name, func(t *testing.T) { wantCode(t, Copy(dir, c.from, c.to), c.code) })
	}
	if read(t, dir, "taken.txt") != "t" {
		t.Error("the file copied over was changed")
	}
}

// A link inside a folder refuses the whole copy, before anything is made.
func TestCopyRefusesALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "src/a.txt", "a")
	if err := os.Symlink("a.txt", filepath.Join(dir, "src", "z-link")); err != nil {
		t.Skip("links cannot be made here:", err)
	}
	wantCode(t, Copy(dir, "src", "dst"), proto.CodeInvalid)
	if _, err := os.Stat(filepath.Join(dir, "dst")); !os.IsNotExist(err) {
		t.Errorf("a part copy was left: %v", err)
	}
}

// A link given as what to copy is not followed, to a folder or to git's own.
func TestCopyRefusesALinkAsTheSource(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "d/a.txt", "a")
	put(t, dir, ".git/config", "[core]")
	for _, c := range []struct{ link, target string }{{"to-folder", "d"}, {"to-git", ".git"}} {
		if err := os.Symlink(c.target, filepath.Join(dir, c.link)); err != nil {
			t.Skip("links cannot be made here:", err)
		}
		wantCode(t, Copy(dir, c.link, c.link+"-copy"), proto.CodeInvalid)
		if _, err := os.Lstat(filepath.Join(dir, c.link+"-copy")); !os.IsNotExist(err) {
			t.Errorf("%s was copied: %v", c.link, err)
		}
	}
}

// A file that grew after the copy was planned is refused, not copied past
// the size the plan counted.
func TestCopyRefusesAFileThatGrew(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a.txt", "abc")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	wantCode(t, copyFile(root, "a.txt", "b.txt", copied{rel: "a.txt", mode: 0o644, size: 2}), proto.CodeConflict)
	if err := copyFile(root, "a.txt", "c.txt", copied{rel: "a.txt", mode: 0o644, size: 3}); err != nil || read(t, dir, "c.txt") != "abc" {
		t.Errorf("a file as planned: %v", err)
	}
}

func TestCreateStartsAFileWithItsContent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := Create(dir, "a.go", proto.KindFile, []byte("package a\n")); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, "a.go") != "package a\n" {
		t.Error("the content was not written")
	}
	wantCode(t, Create(dir, "d", proto.KindDir, []byte("x")), proto.CodeInvalid)
	wantCode(t, Create(dir, "big.txt", proto.KindFile, make([]byte, proto.MaxNewFileContent+1)), proto.CodeInvalid)
}

func TestUnderListsTheFilesOfAFolderOrOneFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "d/a.txt", "a")
	put(t, dir, "d/e/b.txt", "b")
	put(t, dir, "d/.git/config", "[core]")
	got := Under(dir, "d", 10)
	slices.Sort(got)
	if !slices.Equal(got, []string{"d/a.txt", "d/e/b.txt"}) {
		t.Errorf("Under(d) = %v", got)
	}
	if got := Under(dir, "d/a.txt", 10); !slices.Equal(got, []string{"d/a.txt"}) {
		t.Errorf("Under(d/a.txt) = %v", got)
	}
	if got := Under(dir, "d", 1); len(got) != 1 {
		t.Errorf("Under with a limit of 1 = %v", got)
	}
}

// Local history keeps every file of a folder before it is moved or deleted,
// and after it is moved or copied, so each one can be put back.
func TestHistoryKeepsEachFileOfAFolderThatMovesOrIsCopied(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	put(t, root, "d/a.txt", "a")
	put(t, root, "d/e/b.txt", "b")
	h := &fakeHistory{read: make(chan struct{})}
	srv, checkout := served(t, root, h)
	call := dial(t, srv, proto.RoleOwner)
	at := func(p string) proto.PathParams { return proto.PathParams{CheckoutParams: checkout, Path: p} }
	you := proto.HistoryAuthor{Kind: proto.AuthorYou}
	for _, c := range []struct {
		method string
		params any
		want   []historyCall
	}{
		{"files.rename", proto.MoveParams{PathParams: at("d"), To: "m"}, []historyCall{{"d/a.txt", proto.HistoryAuthor{}}, {"d/e/b.txt", proto.HistoryAuthor{}}, {"m/a.txt", you}, {"m/e/b.txt", you}}},
		{"files.copy", proto.MoveParams{PathParams: at("m"), To: "c"}, []historyCall{{"c/a.txt", you}, {"c/e/b.txt", you}}},
		{"files.delete", at("c"), []historyCall{{"c/a.txt", proto.HistoryAuthor{}}, {"c/e/b.txt", proto.HistoryAuthor{}}}},
	} {
		h.mu.Lock()
		h.records = nil
		h.mu.Unlock()
		if e := call(c.method, c.params); e != nil {
			t.Fatalf("%s: %v", c.method, e)
		}
		h.mu.Lock()
		got := slices.Clone(h.records)
		h.mu.Unlock()
		if !slices.Equal(got, c.want) {
			t.Errorf("%s kept %v, want %v", c.method, got, c.want)
		}
	}
}
