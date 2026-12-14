package vcs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestPushThatWouldSendMoreNeedsConfirming(t *testing.T) {
	t.Parallel()
	work, remote := repos(t)
	git(t, work, "branch", "unpublished")
	git(t, work, "push", "origin", "unpublished")
	git(t, work, "switch", "unpublished")
	write(t, work, "secret.txt", "s\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-m", "not to be sent")
	git(t, work, "switch", "main")
	write(t, work, "a.txt", "two\n")
	git(t, work, "commit", "-am", "second")
	git(t, work, "config", "push.default", "matching")
	before := git(t, remote, "rev-parse", "unpublished")

	_, err := Push(ctx, work, proto.PushParams{})
	var e *proto.Error
	if !errors.As(err, &e) || e.Code != proto.CodeConflict || e.Detail == "" {
		t.Fatalf("push: %v", err)
	}
	if git(t, remote, "rev-parse", "unpublished") != before || git(t, remote, "rev-parse", "main") == git(t, work, "rev-parse", "main") {
		t.Fatal("something was pushed")
	}
	if _, err := Push(ctx, work, proto.PushParams{Confirm: "another reason"}); err == nil {
		t.Fatal("a different confirmation was accepted")
	}
	if _, err := Push(ctx, work, proto.PushParams{Confirm: e.Detail}); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "missing"
	}
	return string(b)
}

func TestRevertKeepsWhatIsNotInTheLastCommit(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "new.txt", "new\n")
	git(t, work, "add", "new.txt")
	write(t, work, "gone.txt", "only in the index\n")
	git(t, work, "add", "gone.txt")
	if err := os.Remove(filepath.Join(work, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, work, "meant.txt", "intent\n")
	git(t, work, "add", "--intent-to-add", "meant.txt")
	git(t, work, "mv", "old name.txt", "renamed.txt")

	// The client sends both names of a rename.
	if err := Revert(ctx, work, []string{"new.txt", "gone.txt", "meant.txt", "old name.txt", "renamed.txt"}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"new.txt": "new\n", "gone.txt": "only in the index\n", "meant.txt": "intent\n",
		"renamed.txt": "moved\nfile\nkeeps\nits\nlines\n", "old name.txt": "moved\nfile\nkeeps\nits\nlines\n",
	} {
		if got := read(t, work, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if staged := git(t, work, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("still staged: %s", staged)
	}
}

func TestRevertOfARenameLeavesAFileMadeAgainUnderTheOldName(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "mv", "old name.txt", "renamed.txt")
	write(t, work, "old name.txt", "made again\n")
	if err := Revert(ctx, work, []string{"renamed.txt"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, work, "old name.txt"); got != "made again\n" {
		t.Errorf("old name = %q", got)
	}
	if read(t, work, "renamed.txt") == "missing" {
		t.Error("the new name was deleted")
	}
}
