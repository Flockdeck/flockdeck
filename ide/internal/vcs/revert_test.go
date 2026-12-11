package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A revert adds a commit that undoes one from the log.
func TestARevertUndoesOneCommit(t *testing.T) {
	work, _ := repos(t)
	write(t, work, "b.txt", "b\n")
	added := commitAll(t, work, "add b")
	res, err := RevertCommit(ctx, work, added)
	if err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if _, err := os.Stat(filepath.Join(work, "b.txt")); err == nil || git(t, work, "log", "-1", "--format=%s") != `Revert "add b"` {
		t.Fatal("the commit was not undone")
	}
	wantStatus(t, work)
}

// A revert that conflicts stops for the conflict view with git's message
// ready, and an abort puts the branch back.
func TestAConflictedRevertStopsAndIsAborted(t *testing.T) {
	work, _ := repos(t)
	write(t, work, "a.txt", "first\n")
	first := commitAll(t, work, "first")
	write(t, work, "a.txt", "second\n")
	second := commitAll(t, work, "second")
	res, err := RevertCommit(ctx, work, first)
	if err != nil || len(res.Conflicts) != 1 || res.Conflicts[0].Path != "a.txt" {
		t.Fatal(res, err)
	}
	st := status(t, work)
	if st.Operation != proto.OperationRevert || !strings.HasPrefix(st.MergeMessage, `Revert "first"`) {
		t.Fatalf("%+v", st)
	}
	if _, err := Amend(ctx, work, nil, "x", second); err == nil {
		t.Error("amended during a revert")
	}
	if err := Abort(ctx, work); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "rev-parse", "HEAD"); got != second || read(t, work, "a.txt") != "second\n" {
		t.Errorf("not put back: %s", got)
	}
}

// A reset moves the branch back and leaves the working tree: soft keeps the
// undone commits' changes staged, mixed leaves them unstaged.
func TestAResetMovesTheBranchAndKeepsTheFiles(t *testing.T) {
	for mode, want := range map[proto.ResetMode]string{proto.ResetSoft: "A. b.txt", proto.ResetMixed: "?? b.txt"} {
		work, _ := repos(t)
		base := git(t, work, "rev-parse", "HEAD")
		write(t, work, "b.txt", "b\n")
		head := commitAll(t, work, "add b")
		if err := Reset(ctx, work, base, mode, head); err != nil {
			t.Fatal(mode, err)
		}
		if got := git(t, work, "rev-parse", "HEAD"); got != base {
			t.Errorf("%s: HEAD %s", mode, got)
		}
		if read(t, work, "b.txt") != "b\n" {
			t.Errorf("%s: the file changed", mode)
		}
		wantStatus(t, work, want)
	}
}

func TestAResetIsRefused(t *testing.T) {
	work, tip := diverged(t, "ours\n", "theirs\n")
	head := git(t, work, "rev-parse", "HEAD")
	base := git(t, work, "rev-parse", "HEAD~1")
	code(t, Reset(ctx, work, base, "hard", head), proto.CodeInvalid)
	code(t, Reset(ctx, work, base, proto.ResetMixed, base), proto.CodeConflict)
	code(t, Reset(ctx, work, tip, proto.ResetMixed, head), proto.CodeInvalid)
	code(t, Reset(ctx, work, "--hard", proto.ResetMixed, head), proto.CodeInvalid)
	if got := git(t, work, "rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD moved to %s", got)
	}
}
