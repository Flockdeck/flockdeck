package vcs

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// swapForLink puts a link to a new folder outside the checkout in place of
// the checkout's folder sub, with a.txt in it holding text, and returns the
// outside folder.
func swapForLink(t *testing.T, work, text string) string {
	t.Helper()
	outside := t.TempDir()
	write(t, outside, "a.txt", text)
	if err := os.RemoveAll(filepath.Join(work, "sub")); err != nil {
		t.Fatal(err)
	}
	linkFolder(t, filepath.Join(work, "sub"), outside)
	return outside
}

// Git writes that name paths, or take them from the working tree, are not
// made through a folder swapped for a link: git for Windows follows a
// junction as if it were a folder, and writes the file behind it.
func TestGitWritesDoNotGoThroughALink(t *testing.T) {
	t.Parallel()
	t.Run("revert", func(t *testing.T) {
		work, _ := repos(t)
		write(t, work, "sub/a.txt", "one\n")
		commitAll(t, work, "sub")
		outside := swapForLink(t, work, "outside\n")
		code(t, Revert(ctx, work, []string{"sub/a.txt"}), proto.CodeInvalid)
		if got := read(t, outside, "a.txt"); got != "outside\n" {
			t.Errorf("the file behind the link holds %q", got)
		}
	})
	t.Run("hard reset", func(t *testing.T) {
		work, _ := repos(t)
		write(t, work, "sub/a.txt", "one\n")
		base := commitAll(t, work, "one")
		write(t, work, "sub/a.txt", "two\n")
		head := commitAll(t, work, "two")
		outside := swapForLink(t, work, "two\n")
		code(t, Reset(ctx, work, base, proto.ResetHard, head), proto.CodeInvalid)
		if got := read(t, outside, "a.txt"); got != "two\n" {
			t.Errorf("the file behind the link holds %q", got)
		}
		if got := git(t, work, "rev-parse", "HEAD"); got != head {
			t.Errorf("the branch moved to %s", got)
		}
	})
	// Each switch from its own checkout: one that went through moved HEAD.
	for name, switchTo := range map[string]func(work, base string) error{
		"switch":            func(work, _ string) error { return Switch(ctx, work, "old", false) },
		"new branch switch": func(work, base string) error { return CreateBranch(ctx, work, "new", base, true) },
	} {
		t.Run(name, func(t *testing.T) {
			work, _ := repos(t)
			write(t, work, "sub/a.txt", "one\n")
			base := commitAll(t, work, "one")
			git(t, work, "branch", "old", base)
			write(t, work, "sub/a.txt", "two\n")
			head := commitAll(t, work, "two")
			outside := swapForLink(t, work, "two\n")
			code(t, switchTo(work, base), proto.CodeInvalid)
			if got := read(t, outside, "a.txt"); got != "two\n" {
				t.Errorf("the file behind the link holds %q", got)
			}
			if got := git(t, work, "rev-parse", "HEAD"); got != head {
				t.Errorf("HEAD moved to %s", got)
			}
			if fi, err := os.Lstat(filepath.Join(work, "sub")); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 && fi.Mode()&os.ModeIrregular == 0 {
				t.Error("the link was replaced by a folder")
			}
		})
	}
	t.Run("take one side", func(t *testing.T) {
		work, _ := repos(t)
		write(t, work, "sub/a.txt", "base\n")
		commitAll(t, work, "base")
		git(t, work, "checkout", "-q", "-b", "other")
		write(t, work, "sub/a.txt", "theirs\n")
		commitAll(t, work, "theirs")
		git(t, work, "checkout", "-q", "main")
		write(t, work, "sub/a.txt", "ours\n")
		commitAll(t, work, "ours")
		cmd := exec.Command("git", "merge", "other")
		cmd.Dir = work
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("merged cleanly: %s", out)
		}
		marked := read(t, work, "sub/a.txt")
		outside := swapForLink(t, work, marked)
		code(t, Resolve(ctx, work, "sub/a.txt", "theirs"), proto.CodeInvalid)
		if got := read(t, outside, "a.txt"); got != marked {
			t.Errorf("the file behind the link holds %q", got)
		}
	})
}

// A hard link in the checkout to one of Flockdeck's own files is not shown
// in a diff, though git lists it as a new file.
func TestAHardLinkToAStateFileHasNoDiff(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	state := t.TempDir()
	write(t, state, "keys.json", "secret\n")
	if err := os.Link(filepath.Join(state, "keys.json"), filepath.Join(work, "k.txt")); err != nil {
		t.Skip(err)
	}
	files.Protect(state)
	defer files.Protect(filepath.Join(state, "nothing"))
	for _, side := range []Side{Unstaged, SinceCommit} {
		d, err := Diff(ctx, work, "k.txt", side)
		code(t, err, proto.CodeForbidden)
		if d.Diff != "" {
			t.Errorf("%v: %s", side, d.Diff)
		}
	}
	_, err := Blame(ctx, work, "k.txt")
	code(t, err, proto.CodeForbidden)
}
