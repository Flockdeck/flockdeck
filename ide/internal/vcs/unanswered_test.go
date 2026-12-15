package vcs

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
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

// failRun makes each git command with all of words fail with
// context.DeadlineExceeded until the test ends. Not for a parallel test.
func failRun(t *testing.T, words ...string) {
	t.Helper()
	restore := gitx.Intercept(func(_ context.Context, args []string) error {
		for _, w := range words {
			if !slices.Contains(args, w) {
				return nil
			}
		}
		return context.DeadlineExceeded
	})
	t.Cleanup(restore)
}

// The commits a push of a branch with no upstream would send, which git did
// not count, fail the status: they read as nothing to push.
func TestANewBranchGitDidNotCountIsAnErrorNotNothingToPush(t *testing.T) {
	work, _ := repos(t)
	git(t, work, "switch", "-c", "fresh")
	write(t, work, "a.txt", "two\n")
	git(t, work, "commit", "-am", "second")
	failRun(t, "rev-list", "--count")
	if res, err := Status(ctx, "p", work); err == nil {
		t.Fatalf("a count git did not give is ahead %d and no error", res.Checkout.Ahead)
	}
}

// A shelf whose repository's first commits git did not give is not made: kept
// without them, it was never found again once the folder was renamed.
func TestAShelveWhoseRootsGitDidNotGiveFails(t *testing.T) {
	work, _ := repos(t)
	store := OpenShelves(t.TempDir())
	write(t, work, "a.txt", "mine\n")
	failRun(t, "rev-list", "--max-parents=0")
	_, err := Shelve(ctx, work, store, shelfProject, "", proto.ShelveParams{CheckoutParams: proto.CheckoutParams{ProjectID: shelfProject}, Name: "mine", Paths: []string{"a.txt"}})
	if err == nil {
		t.Fatal("shelved without its roots")
	}
	if len(shelfList(t, store, "")) != 0 {
		t.Error("a shelf was kept")
	}
	if text := read(t, work, "a.txt"); text != "mine\n" {
		t.Errorf("the change was taken out: %q", text)
	}
}

// A branch git did not check, as at its deadline on a loaded machine, is an
// error, not "not a branch name" or "there is no branch": the merge and
// rebase that asked said so of a branch that was there.
func TestABranchGitDidNotCheckIsAnErrorNotNoBranch(t *testing.T) {
	work, _ := repos(t)
	git(t, work, "branch", "other")
	for _, words := range [][]string{{"check-ref-format"}, {"show-ref"}} {
		t.Run(words[0], func(t *testing.T) {
			failRun(t, words...)
			err := localBranch(ctx, work, "other")
			if err == nil || strings.Contains(err.Error(), "not a branch name") || strings.Contains(err.Error(), "there is no branch") {
				t.Fatalf("error %v, want git's failure", err)
			}
		})
	}
	if err := localBranch(ctx, work, "other"); err != nil {
		t.Fatal(err)
	}
	if err := localBranch(ctx, work, "none"); err == nil {
		t.Fatal("a branch that is not there was found")
	}
}

// A panic in a read shared between callers is their error, and the next
// read runs: it ended the host, and recovered without an answer it would
// have left every caller of that key waiting for good.
func TestAPanicInASharedReadIsItsCallersError(t *testing.T) {
	var s share[int]
	if _, err := s.get(ctx, "k", func(context.Context) (int, error) {
		var empty []int
		return empty[0], nil
	}); err == nil {
		t.Fatal("a read that panicked gave no error")
	}
	if n, err := s.get(ctx, "k", func(context.Context) (int, error) { return 7, nil }); err != nil || n != 7 {
		t.Fatalf("the next read: %d, %v", n, err)
	}
}

// A panic in work run meanwhile is raised again in the request that waits
// for it, whose own recover makes it that request's error; in a goroutine of
// its own it ended the host.
func TestAPanicMeanwhileIsTheWaitersPanic(t *testing.T) {
	wait := meanwhile(func() { panic("empty answer") })
	defer func() {
		if p := recover(); p != "empty answer" {
			t.Fatalf("recovered %v", p)
		}
	}()
	wait()
	t.Fatal("waited past a panic")
}

// A file written while a shelf is made, after its patch was read and before
// it is reverted, holds what the shelf does not: it is left as it is, and
// the shelve's answer names it. The others are reverted.
func TestAFileWrittenWhileShelvingIsNotReverted(t *testing.T) {
	work, _ := repos(t)
	store := OpenShelves(t.TempDir())
	write(t, work, "a.txt", "mine\n")
	write(t, work, "b.txt", "also mine\n")
	var once sync.Once
	restore := gitx.Intercept(func(_ context.Context, args []string) error {
		if slices.Contains(args, "--max-parents=0") {
			once.Do(func() { write(t, work, "a.txt", "written meanwhile\n") })
		}
		return nil
	})
	t.Cleanup(restore)
	s, err := Shelve(ctx, work, store, shelfProject, "", proto.ShelveParams{CheckoutParams: proto.CheckoutParams{ProjectID: shelfProject}, Name: "mine", Paths: []string{"a.txt", "b.txt"}})
	if err != nil || !slices.Equal(s.Left, []string{"a.txt"}) {
		t.Fatalf("shelve left %q, %v", s.Left, err)
	}
	if text := read(t, work, "a.txt"); text != "written meanwhile\n" {
		t.Errorf("a.txt is %q", text)
	}
	if text := read(t, work, "b.txt"); text != "missing" {
		t.Errorf("b.txt was not reverted: %q", text)
	}
	if list := shelfList(t, store, ""); len(list) != 1 {
		t.Fatalf("shelves %+v", list)
	}
}
