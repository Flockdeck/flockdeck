package vcs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

const marker = "<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> c0ffee\n"
const renamed = "<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> side\n"

func conflictedFile(path string) []proto.ConflictFile {
	return []proto.ConflictFile{{Path: path, Ours: true, Theirs: true}}
}

func contents(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The file is replaced, never rewritten in place, so that a failed write cannot
// truncate it. A second link to the old file shows which happened.
func TestRenamingMarkersReplacesTheFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", marker)
	path, old := filepath.Join(dir, "a.txt"), filepath.Join(dir, "old")
	if err := os.Link(path, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	nameTheirs(dir, conflictedFile("a.txt"), "c0ffee", "side")
	if got := contents(t, path); got != renamed {
		t.Fatalf("file %q", got)
	}
	if got := contents(t, old); got != marker {
		t.Fatalf("the old file was written to: %q", got)
	}
	if after, _ := os.Stat(path); after.Mode() != before.Mode() {
		t.Fatalf("mode %v, was %v", after.Mode(), before.Mode())
	}
	if left, _ := os.ReadDir(dir); len(left) != 2 {
		t.Fatal("a temporary file was left:", left)
	}
}

func TestRenamingMarkersStaysInTheCheckout(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	write(t, outside, "a.txt", marker)
	link := filepath.Join(dir, "sub")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Skipf("mklink: %v %s", err, out)
		}
	} else if err := os.Symlink(outside, link); err != nil {
		t.Skip(err)
	}
	nameTheirs(dir, conflictedFile("sub/a.txt"), "c0ffee", "side")
	if got := contents(t, filepath.Join(outside, "a.txt")); got != marker {
		t.Fatalf("a file outside the checkout was changed: %q", got)
	}
}

func TestOnlyALargeMergeDiffIsCut(t *testing.T) {
	_, side := branched(t)
	if text, cut, err := branchDiff(ctx, side, "HEAD~1...HEAD", 8); err != nil || !cut || text != "" {
		t.Fatalf("%q %v %v", text, cut, err)
	}
	_, cut, err := branchDiff(ctx, side, "no-such-commit...HEAD", maxMergeDiff)
	if err == nil || cut || errors.Is(err, gitx.ErrTooLarge) {
		t.Fatalf("a failed diff: cut %v, %v", cut, err)
	}
}

// The merge preview names the branch's last commit without checking its
// signature: with log.showSignature set, git would run gpg.program.
func TestThePreviewChecksNoSignature(t *testing.T) {
	main, _ := repos(t)
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	_, marker := gittest.SignedHead(t, side)
	// Set for the agent's worktree only, they pass the check of the project
	// folder's config before a merge.
	git(t, main, "config", "extensions.worktreeConfig", "true")
	program := git(t, side, "config", "gpg.program")
	git(t, side, "config", "--unset", "gpg.program")
	git(t, side, "config", "--unset", "log.showSignature")
	git(t, side, "config", "--worktree", "gpg.program", program)
	git(t, side, "config", "--worktree", "log.showSignature", "true")
	s, err := MergePreview(ctx, side, main)
	if err != nil || s.Subject != "signed" {
		t.Fatalf("subject %q, %v", s.Subject, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the preview ran the repository's gpg.program")
	}
}
