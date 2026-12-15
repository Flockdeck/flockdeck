package gitx

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

// Unanswered tells git that gave no answer from git that answered with a
// refusal, which callers report as they always have.
func TestUnansweredIsNoAnswerNotARefusal(t *testing.T) {
	failed := func(said string) error { return &commandError{msg: "git x: " + said, full: said} }
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"timed out", &timeoutError{msg: "git status: gave up after 20s"}, true},
		{"caller stopped", fmt.Errorf("git status: %w", context.Canceled), true},
		{"index locked", failed("fatal: Unable to create 'C:/r/.git/index.lock': File exists."), true},
		{"ref locked", failed("error: cannot lock ref 'refs/heads/a': is at 1 but expected 2"), true},
		{"index being replaced", failed("fatal: index file open failed: Permission denied"), true},
		{"refused", failed("fatal: refusing to merge unrelated histories"), false},
		{"no commit", failed("fatal: ambiguous argument 'HEAD': unknown revision"), false},
		{"nil", nil, false},
	} {
		if got := Unanswered(c.err); got != c.want {
			t.Errorf("%s: Unanswered = %v, want %v", c.name, got, c.want)
		}
	}
}

// A worktree whose status git did not give is unreadable, not one with
// nothing changed: the worktree list showed it as clean.
func TestAStatusGitDidNotGiveIsUnreadable(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	withHook(t, func(_ context.Context, args []string) error {
		if slices.Contains(args, "status") {
			return context.DeadlineExceeded
		}
		return nil
	})
	if st := StatusOf(repo); !st.Unreadable {
		t.Fatalf("status %+v, want unreadable", st)
	}
}
