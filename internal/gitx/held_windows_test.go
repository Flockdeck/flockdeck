//go:build windows

package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/heldfile"
)

// holdFor holds the file at path, as a virus scanner may, for d or until the
// test ends.
func holdFor(t *testing.T, path string, d time.Duration) {
	t.Helper()
	release, err := heldfile.Hold(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-time.After(d):
		case <-done:
		}
		release()
	}()
	t.Cleanup(func() { close(done) })
}

// git add with the index held past git's own tries, which give up after
// about a quarter of a second with "unable to write new index file", goes
// through once the index is let go.
func TestAnAddWaitsOutAHeldIndex(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	commitIn(t, repo, "a.txt", "one\n", "first")
	writeIn(t, repo, "b.txt", "two\n")
	holdFor(t, filepath.Join(repo, ".git", "index"), 600*time.Millisecond)
	if err := WriteIndex(repo, "", "add", "--", "b.txt"); err != nil {
		t.Fatal(err)
	}
	if got := gitRun(t, repo, "diff", "--cached", "--name-only"); strings.TrimSpace(got) != "b.txt" {
		t.Fatalf("staged %q", got)
	}
}

// A commit is not run again for a held index: it may have moved its branch
// before it failed to put the index in place.
func TestACommitIsNotRunAgainForAHeldIndex(t *testing.T) {
	failed := &commandError{msg: "git commit: fatal: unable to write new index file", full: "fatal: unable to write new index file"}
	if indexOpenElsewhere(failed, []string{"commit", "-m", "x"}) {
		t.Error("a commit would run again")
	}
	if !indexOpenElsewhere(failed, []string{"-c", "core.x=y", "add", "a"}) {
		t.Error("an add would not run again")
	}
}

// A worktree with a file held open is removed: git drops its record and
// fails to delete the folder, which is deleted once the file is let go.
func TestAWorktreeWithAFileHeldForAMomentIsRemoved(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	commitIn(t, repo, "a.txt", "one\n", "first")
	tree := filepath.Join(t.TempDir(), "tree")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "topic", tree)
	writeIn(t, tree, "held.txt", "x\n")
	holdFor(t, filepath.Join(tree, "held.txt"), 500*time.Millisecond)
	if err := Remove(repo, tree, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(tree); !os.IsNotExist(err) {
		t.Fatalf("the folder is still there: %v", err)
	}
}
