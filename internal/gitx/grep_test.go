package gitx

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The index stands for the files unless an attributes file names a filter,
// in the checkout or in the repository's own; one that only sets other
// attributes changes nothing.
func TestTheIndexHoldsTheWorkingTreeUnlessAFilterIsNamed(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plain := newRepo(t)
	write(filepath.Join(plain, "docs", ".gitattributes"), "*.md text eol=lf\n")
	gitRun(t, plain, "add", "-A")
	if !IndexHoldsWorkingTree(ctx, plain) {
		t.Error("attributes without a filter: the index does not stand for the files")
	}
	tracked := newRepo(t)
	write(filepath.Join(tracked, "assets", ".gitattributes"), "*.psd filter=lfs diff=lfs merge=lfs -text\n")
	gitRun(t, tracked, "add", "-A")
	if IndexHoldsWorkingTree(ctx, filepath.Join(tracked, "assets")) {
		t.Error("a filter named in a tracked attributes file: the index stands for the files")
	}
	own := newRepo(t)
	write(filepath.Join(own, ".git", "info", "attributes"), "secret/** filter=git-crypt\n")
	if IndexHoldsWorkingTree(ctx, own) {
		t.Error("a filter named in the repository's own attributes: the index stands for the files")
	}
}

// WorkingChanges names the files the working tree changed or removed from
// the folder asked about, and not a change only staged.
func TestWorkingChangesAreNamedFromTheFolder(t *testing.T) {
	repo := newRepo(t)
	sub := filepath.Join(repo, "sub")
	for _, f := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, f), []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-qm", "files")
	_ = os.WriteFile(filepath.Join(sub, "a.txt"), []byte("changed"), 0o600)
	_ = os.Remove(filepath.Join(sub, "b.txt"))
	_ = os.WriteFile(filepath.Join(sub, "c.txt"), []byte("staged"), 0o600)
	gitRun(t, repo, "add", "sub/c.txt")
	got, err := WorkingChanges(context.Background(), sub)
	if err != nil || !slices.Equal(got, []string{"a.txt", "b.txt"}) {
		t.Errorf("got %q %v, want a.txt and b.txt", got, err)
	}
}
