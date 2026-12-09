package files

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// foldsCase reports whether this system treats .GIT as .git.
func foldsCase() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

func TestGitFolderIsHiddenInAnyLetterCase(t *testing.T) {
	if !foldsCase() {
		t.Skip("names are matched exactly on this system")
	}
	dir := t.TempDir()
	put(t, dir, ".GIT/refs/heads/secret-branch", "x")
	put(t, dir, "a.txt", "a")

	res, err := Tree(dir, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entries {
		if e.Name != "a.txt" {
			t.Errorf("tree lists %q", e.Name)
		}
	}

	snap, ok := snapshot(dir, ".")
	if !ok {
		t.Fatal("no snapshot")
	}
	for name := range snap {
		if name != "a.txt" {
			t.Errorf("snapshot has %q", name)
		}
	}

	paths, _, err := listFiles(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if p != "a.txt" {
			t.Errorf("file list has %q", p)
		}
	}
}

func TestGitNameIsMatchedExactlyOnLinux(t *testing.T) {
	if foldsCase() {
		t.Skip("names fold on this system")
	}
	if !isGitName(".git") || isGitName(".GIT") {
		t.Error("linux must match .git exactly")
	}
}

func TestRevealRefusesTheStateDirectoryAndGit(t *testing.T) {
	root := t.TempDir()
	put(t, root, ".git/HEAD", "ref")
	put(t, root, "state/host.json", "{}")
	put(t, root, "ok.txt", "")
	Protect(filepath.Join(root, "state"))
	t.Cleanup(func() { Protect("") })
	projects, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	var shown []string
	call := reveal(projects, func(context.Context) bool { return true }, func(p string, _ bool) error {
		shown = append(shown, p)
		return nil
	})
	ask := func(path string) error {
		_, err := call(context.Background(), nil, proto.PathParams{CheckoutParams: proto.CheckoutParams{ProjectID: project.ID}, Path: path})
		return err
	}
	for _, bad := range []string{"state", "state/host.json", ".git", ".git/HEAD"} {
		if ask(bad) == nil {
			t.Errorf("revealed %q", bad)
		}
	}
	if len(shown) != 0 {
		t.Fatal("opened", shown)
	}
	if err := ask("ok.txt"); err != nil || len(shown) != 1 {
		t.Fatal(shown, err)
	}
}
