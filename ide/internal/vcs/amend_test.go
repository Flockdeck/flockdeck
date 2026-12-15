package vcs

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestAmendReplacesTheLastCommitWithTheChosenFiles(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// Something else commits between the check of the branch and the amend: git
// amends that commit, so the branch goes back to it and the amend is refused,
// with what it took in still staged.
func TestAnAmendOfACommitThatArrivedMeanwhileIsUndone(t *testing.T) {
	work, _ := repos(t)
	shown := git(t, work, "rev-parse", "HEAD")
	var agent string
	committing = func(string) {
		write(t, work, "agent.txt", "agent\n")
		git(t, work, "add", "agent.txt")
		git(t, work, "commit", "-qm", "the agent's commit", "--", "agent.txt")
		agent = git(t, work, "rev-parse", "HEAD")
	}
	t.Cleanup(func() { committing = func(string) {} })
	write(t, work, "a.txt", "mine\n")
	_, err := Amend(ctx, work, []string{"a.txt"}, "reworded", shown)
	code(t, err, proto.CodeConflict)
	if got := git(t, work, "rev-parse", "HEAD"); got != agent {
		t.Fatalf("HEAD is %s, want the agent's %s", got, agent)
	}
	if got := git(t, work, "log", "-1", "--format=%B"); got != "the agent's commit" {
		t.Errorf("message %q", got)
	}
	wantStatus(t, work, "M. a.txt")
}

// A root commit, and a merge commit, are amended with their parents kept.
func TestAmendKeepsTheParentsOfARootOrAMergeCommit(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	git(t, root, "init", "-q", "-b", "main")
	git(t, root, "config", "user.email", "t@example.com")
	git(t, root, "config", "user.name", "t")
	write(t, root, "a.txt", "a\n")
	first := commitAll(t, root, "first")
	if _, err := Amend(ctx, root, nil, "the first", first); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "rev-list", "--count", "HEAD"); got != "1" {
		t.Errorf("a root amend left %s commits", got)
	}

	work, _ := repos(t)
	git(t, work, "checkout", "-q", "-b", "other")
	write(t, work, "o.txt", "o\n")
	commitAll(t, work, "other")
	git(t, work, "checkout", "-q", "main")
	write(t, work, "m.txt", "m\n")
	commitAll(t, work, "main")
	git(t, work, "merge", "-q", "--no-edit", "other")
	merge := git(t, work, "rev-parse", "HEAD")
	parents := git(t, work, "rev-parse", "HEAD^@")
	if _, err := Amend(ctx, work, nil, "merged other", merge); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "rev-parse", "HEAD^@"); got != parents {
		t.Errorf("parents %q, want %q", got, parents)
	}
}

func TestASigningProgramTheRepositoryNamesStopsACommit(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	bin := t.TempDir()
	marker := filepath.Join(bin, "ran")
	program := filepath.Join(bin, "sign")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch '"+filepath.ToSlash(marker)+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, work, "config", "commit.gpgsign", "true")
	git(t, work, "config", "gpg.program", filepath.ToSlash(program))
	write(t, work, "a.txt", "changed\n")
	_, err := Commit(ctx, work, []string{"a.txt"}, "signed", head)
	code(t, err, proto.CodeGit)
	_, err = Amend(ctx, work, nil, "reworded", head)
	code(t, err, proto.CodeGit)
	if got := git(t, work, "rev-parse", "HEAD"); got != head {
		t.Errorf("a commit was made: %s", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the signing program ran")
	}
	wantStatus(t, work, ".M a.txt")
}
