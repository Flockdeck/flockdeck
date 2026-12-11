package vcs

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestAmendReplacesTheLastCommitWithTheChosenFiles(t *testing.T) {
	work, _ := repos(t)
	write(t, work, "b.txt", "b\n")
	head := commitAll(t, work, "add b")
	parent := git(t, work, "rev-parse", "HEAD~1")
	write(t, work, "c.txt", "c\n")
	write(t, work, "a.txt", "left out\n")

	res, err := Amend(ctx, work, []string{"c.txt"}, "add b and c", head)
	if err != nil {
		t.Fatal(err)
	}
	if res.Commit == head || git(t, work, "rev-parse", "HEAD~1") != parent {
		t.Fatalf("the amend did not replace %s: now %s", head, res.Commit)
	}
	if got := git(t, work, "log", "-1", "--format=%B"); got != "add b and c" {
		t.Errorf("message %q", got)
	}
	if got := git(t, work, "show", "--name-only", "--format=", "HEAD"); got != "b.txt\nc.txt" {
		t.Errorf("files %q", got)
	}
	wantStatus(t, work, ".M a.txt")
}

func TestAnAmendWithNoFilesChangesOnlyTheMessage(t *testing.T) {
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "staged\n")
	git(t, work, "add", "a.txt")
	if _, err := Amend(ctx, work, nil, "reworded\n\nwith a body", head); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "log", "-1", "--format=%B"); got != "reworded\n\nwith a body" {
		t.Errorf("message %q", got)
	}
	if got := git(t, work, "show", "--name-only", "--format=", "HEAD"); got != "a.txt\nold name.txt" {
		t.Errorf("the amend changed the files: %q", got)
	}
	wantStatus(t, work, "M. a.txt")
}

func TestAmendRefusals(t *testing.T) {
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	_, err := Amend(ctx, work, nil, "m", "")
	code(t, err, proto.CodeInvalid)
	_, err = Amend(ctx, work, nil, "  ", head)
	code(t, err, proto.CodeInvalid)
	_, err = Amend(ctx, work, nil, "m", strings.Repeat("0", 40))
	code(t, err, proto.CodeConflict)
	if got := git(t, work, "rev-parse", "HEAD"); got != head {
		t.Errorf("a refused amend moved HEAD to %s", got)
	}

	// A merge in progress.
	git(t, work, "checkout", "-q", "-b", "other")
	write(t, work, "a.txt", "theirs\n")
	commitAll(t, work, "theirs")
	git(t, work, "checkout", "-q", "main")
	write(t, work, "a.txt", "ours\n")
	ours := commitAll(t, work, "ours")
	cmd := exec.Command("git", "merge", "other")
	cmd.Dir = work
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("the merge did not stop: %s", out)
	}
	_, err = Amend(ctx, work, nil, "m", ours)
	code(t, err, proto.CodeConflict)
}

func TestTheLastCommitSaysWhereItWasPushed(t *testing.T) {
	work, _ := repos(t)
	last, err := LastCommitOf(ctx, work)
	if err != nil || last.Subject != "first" || last.Message != "first" || !slices.Equal(last.Pushed, []string{"origin/main"}) {
		t.Fatalf("%+v %v", last, err)
	}
	write(t, work, "b.txt", "b\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-qm", "local\n\nnot pushed")
	last, err = LastCommitOf(ctx, work)
	if err != nil || last.Message != "local\n\nnot pushed" || len(last.Pushed) != 0 {
		t.Fatalf("%+v %v", last, err)
	}

	fresh := t.TempDir()
	git(t, fresh, "init", "-q")
	_, err = LastCommitOf(ctx, fresh)
	code(t, err, proto.CodeNotFound)
}
