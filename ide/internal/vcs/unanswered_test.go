package vcs

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/internal/gitx"
)

// failMergeTree makes each git merge-tree fail with err until the test ends.
// Not for a parallel test: the hook is the process's.
func failMergeTree(t *testing.T, err error) {
	t.Helper()
	restore := gitx.Intercept(func(_ context.Context, args []string) error {
		if slices.Contains(args, "merge-tree") {
			return err
		}
		return nil
	})
	t.Cleanup(restore)
}

// clashingBranches makes two worktrees of a new repository that change the
// same line, both committed, and gives the repository's folder.
func clashingBranches(t *testing.T) string {
	t.Helper()
	main, _ := repos(t)
	write(t, main, "clash.txt", "same\n")
	commitAll(t, main, "base")
	for _, branch := range []string{"a", "b"} {
		path, err := NewWorktree(ctx, main, branch)
		if err != nil {
			t.Fatal(err)
		}
		write(t, path, "clash.txt", branch+"\n")
		commitAll(t, path, branch)
	}
	return main
}

// A forecast git did not answer, as at its deadline on a loaded machine, is
// an error, which the window shows over the forecast it had; it is not a
// forecast of no conflicts. git refusing a comparison is still an answer.
func TestAForecastGitDidNotAnswerIsAnErrorNotNoConflicts(t *testing.T) {
	main := clashingBranches(t)
	trees, err := Worktrees(ctx, main, nil)
	if err != nil {
		t.Fatal(err)
	}

	failMergeTree(t, context.DeadlineExceeded)
	if got, _, err := Forecast(ctx, main, trees); err == nil {
		t.Fatalf("a forecast whose merges timed out gave %+v and no error", got)
	}

	failMergeTree(t, errors.New("fatal: refusing to merge unrelated histories"))
	got, _, err := Forecast(ctx, main, trees)
	if err != nil {
		t.Fatalf("a refusal is an answer, but the forecast failed: %v", err)
	}
	if len(got) != 1 || len(got[0].Conflicts) != 0 {
		t.Fatalf("overlaps %+v, want the one overlap, with no conflicts git could tell", got)
	}
}

// So too the preview of one merge: a prediction that timed out fails the
// preview, where it read as a merge with no conflicts.
func TestAMergePreviewGitDidNotAnswerIsAnError(t *testing.T) {
	main, _ := repos(t)
	write(t, main, "clash.txt", "same\n")
	commitAll(t, main, "base")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "clash.txt", "side\n")
	commitAll(t, side, "side")
	write(t, main, "clash.txt", "main\n")
	commitAll(t, main, "main")

	failMergeTree(t, context.DeadlineExceeded)
	if s, err := MergePreview(ctx, side, main); err == nil {
		t.Fatalf("a preview whose prediction timed out gave conflicts %v and no error", s.Conflicts)
	}
}
