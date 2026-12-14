package vcs

import (
	"os/exec"
	"strings"
	"testing"
)

// conflicted is a checkout part way through a merge: a.txt changed on both
// sides, b.txt deleted on theirs and changed on ours.
func conflicted(t *testing.T) string {
	t.Helper()
	work, _ := repos(t)
	write(t, work, "b.txt", "b\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "b")
	git(t, work, "checkout", "-q", "-b", "other")
	write(t, work, "a.txt", "theirs\n")
	git(t, work, "rm", "-q", "b.txt")
	git(t, work, "commit", "-q", "-a", "-m", "theirs")
	git(t, work, "checkout", "-q", "main")
	write(t, work, "a.txt", "ours\n")
	write(t, work, "b.txt", "b ours\n")
	git(t, work, "commit", "-q", "-a", "-m", "ours")
	cmd := exec.Command("git", "merge", "other")
	cmd.Dir = work
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("merged cleanly: %s", out)
	}
	return work
}

func TestConflictsAreListedAndResolved(t *testing.T) {
	t.Parallel()
	work := conflicted(t)
	list, err := Conflicts(ctx, work)
	if err != nil || len(list.Files) != 2 || list.Files[0].Path != "a.txt" || !list.Files[0].Theirs || list.Files[1].Theirs {
		t.Fatalf("%+v %v", list, err)
	}
	if err := Resolve(ctx, work, "a.txt", ""); err == nil || !strings.Contains(err.Error(), "markers") {
		t.Fatalf("markers did not block: %v", err)
	}
	write(t, work, "a.txt", "both\n=======\n")
	if err := Resolve(ctx, work, "a.txt", ""); err != nil {
		t.Fatal(err)
	}
	if err := Resolve(ctx, work, "a.txt", ""); err == nil {
		t.Fatal("resolved twice")
	}
	if err := Resolve(ctx, work, "b.txt", "theirs"); err == nil {
		t.Fatal("took a side that deleted the file")
	}
	if err := Resolve(ctx, work, "b.txt", "delete"); err != nil {
		t.Fatal(err)
	}
	if list, _ = Conflicts(ctx, work); len(list.Files) != 0 {
		t.Fatalf("left %+v", list)
	}
	if got := git(t, work, "show", ":a.txt"); got != "both\n=======" {
		t.Fatalf("staged %q", got)
	}
}

func TestTakeOneSideWhole(t *testing.T) {
	t.Parallel()
	work := conflicted(t)
	if err := Resolve(ctx, work, "a.txt", "theirs"); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "show", ":a.txt"); got != "theirs" {
		t.Fatalf("staged %q", got)
	}
}
