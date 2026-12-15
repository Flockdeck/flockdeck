package files

import (
	"context"
	"runtime"
	"testing"
)

// foldsCase reports whether this system treats .GIT as .git.
func foldsCase() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

func TestGitFolderIsHiddenInAnyLetterCase(t *testing.T) {
	t.Parallel()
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

	snap, ok := snapshot(dir, ".", nil)
	if !ok {
		t.Fatal("no snapshot")
	}
	for name := range snap {
		if name != "a.txt" {
			t.Errorf("snapshot has %q", name)
		}
	}

	paths, _, err := listFiles(context.Background(), dir, maxListed)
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
	t.Parallel()
	if foldsCase() {
		t.Skip("names fold on this system")
	}
	if !isGitName(".git") || isGitName(".GIT") {
		t.Error("linux must match .git exactly")
	}
}
