package vcs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// stopMidway runs make until it reaches step, where it stops as a host killed
// there would: nothing after runs, deferred calls included.
func stopMidway(t *testing.T, step string, make func()) {
	t.Helper()
	type stop struct{}
	stopAt = func(at string) {
		if at == step {
			panic(stop{})
		}
	}
	defer func() { stopAt = func(string) {} }()
	defer func() {
		if _, ok := recover().(stop); !ok {
			t.Fatalf("it did not reach %s", step)
		}
	}()
	make()
}

// made says whether Flockdeck lists the worktree at path of the repository at
// root as one it made, and so one it may discard.
func made(t *testing.T, root, path string) (listed, isMade bool) {
	t.Helper()
	trees, err := Worktrees(ctx, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range trees {
		if files.SameDir(w.Path, path) {
			return true, w.Made
		}
	}
	return false, false
}

// pendingLeft is how many pending records the repository at root holds.
func pendingLeft(t *testing.T, root string) int {
	t.Helper()
	common, err := gitx.CommonDir(root)
	if err != nil {
		t.Fatal(err)
	}
	return len(pendingPaths(common))
}

// A host stopped once git has made a worktree, before Flockdeck marked it,
// leaves one Flockdeck still knows as its own, so that it can be discarded;
// stopped before git made it, it leaves a record the next start drops.
//
// Not parallel: it sets stopAt, which the parallel tests run past after it.
func TestAWorktreeStoppedWhileMadeIsStillFlockdecks(t *testing.T) {
	t.Run("after git made it", func(t *testing.T) {
		work, _ := repos(t)
		path := gitx.DefaultWorktreePath(work, "idea")
		stopMidway(t, "added", func() { _, _ = NewWorktree(ctx, work, "idea") })
		if listed, isMade := made(t, work, path); !listed || !isMade {
			t.Fatalf("listed %t, made %t", listed, isMade)
		}
		if pendingLeft(t, work) != 0 {
			t.Error("the record stayed once the worktree was marked")
		}
		if _, err := DiscardWorktree(ctx, work, path, nil); err != nil {
			t.Fatalf("discarding it: %v", err)
		}
	})
	t.Run("at the next start", func(t *testing.T) {
		work, _ := repos(t)
		path := gitx.DefaultWorktreePath(work, "idea")
		stopMidway(t, "added", func() { _, _ = NewWorktree(ctx, work, "idea") })
		if err := SettlePending(work); err != nil {
			t.Fatal(err)
		}
		if pendingLeft(t, work) != 0 {
			t.Error("the start left the record")
		}
		if listed, isMade := made(t, work, path); !listed || !isMade {
			t.Fatalf("after the start: listed %t, made %t", listed, isMade)
		}
	})
	t.Run("before git made it", func(t *testing.T) {
		work, _ := repos(t)
		path := gitx.DefaultWorktreePath(work, "idea")
		stopMidway(t, "pending", func() { _, _ = NewWorktree(ctx, work, "idea") })
		if pendingLeft(t, work) != 1 {
			t.Fatal("no record was written before git was asked")
		}
		if err := SettlePending(work); err != nil {
			t.Fatal(err)
		}
		if pendingLeft(t, work) != 0 {
			t.Error("a record of a worktree git never made stayed")
		}
		if listed, _ := made(t, work, path); listed {
			t.Error("a worktree is listed that git never made")
		}
	})
}

// A set stopped partway, by a host killed after its first worktree and before
// the rest, leaves the one made as Flockdeck's, and the record of the one
// not made is dropped at the next start.
func TestAWorktreeSetStoppedPartwayLeavesItsMadeMembersFlockdecks(t *testing.T) {
	root := gittest.MultiRepo(t)
	api, shared := filepath.Join(root, "api"), filepath.Join(root, "libs", "shared")
	stopMidway(t, "member", func() { _, _ = NewWorktreeSet(ctx, root, []string{"api", "libs/shared"}, "login") })
	set := root + "-login"
	first, second := SetMember(set, "api"), SetMember(set, "libs/shared")
	if _, err := os.Stat(second); err == nil {
		t.Fatal("the second member was made: the set did not stop between them")
	}
	for _, dir := range []string{api, shared} {
		if err := SettlePending(dir); err != nil {
			t.Fatal(err)
		}
		if pendingLeft(t, dir) != 0 {
			t.Errorf("%s keeps a record after the start", dir)
		}
	}
	if listed, isMade := made(t, api, first); !listed || !isMade {
		t.Fatalf("the member made: listed %t, made %t", listed, isMade)
	}
	if _, err := DiscardWorktree(ctx, api, first, nil); err != nil {
		t.Fatalf("discarding the member made: %v", err)
	}
}

// Two managers asking for helpers on the same new branch at once: the second
// waits for the first, and is told the branch exists. Run alongside, both
// would find the name free and write the one pending record; git refusing
// the second would take that record away, and a host stopped before the
// first was marked would leave a worktree that is not Flockdeck's. The steps
// are driven into that order here, and the first stops once git made it.
func TestASecondWorktreeOfOneBranchLeavesTheFirstFlockdecks(t *testing.T) {
	work, _ := repos(t)
	path := gitx.DefaultWorktreePath(work, "shared") // before it is taken
	var pendings atomic.Int32
	secondPending, releaseSecond := make(chan struct{}), make(chan struct{})
	second := make(chan error, 1)
	var lost error
	type stop struct{}
	stopAt = func(at string) {
		switch {
		case at == "pending" && pendings.Add(1) == 1:
			go func() {
				_, err := NewWorktree(ctx, work, "shared")
				second <- err
			}()
			select {
			case <-secondPending:
			case <-time.After(2 * time.Second):
			}
		case at == "pending":
			close(secondPending)
			<-releaseSecond
		case at == "added":
			close(releaseSecond)
			select {
			case lost = <-second:
			case <-time.After(2 * time.Second):
			}
			panic(stop{})
		}
	}
	defer func() { stopAt = func(string) {} }()
	func() {
		defer func() {
			if _, ok := recover().(stop); !ok {
				t.Fatal("the first did not reach added")
			}
		}()
		_, _ = NewWorktree(ctx, work, "shared")
	}()
	if lost == nil {
		lost = <-second
	}
	if lost == nil {
		t.Fatal("both were made")
	}
	if listed, isMade := made(t, work, path); !listed || !isMade {
		t.Fatalf("the first worktree is listed %v, Flockdeck's %v", listed, isMade)
	}
}

// Two devices discard one worktree at once: one discards it, its work kept
// first, and the other is told it is gone already.
func TestAWorktreeDiscardedTwiceAtOnceIsDiscardedOnce(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "twice")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "draft.txt", "not committed\n")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() { _, errs[i] = DiscardWorktree(ctx, work, path, nil) })
	}
	wg.Wait()
	won := slices.IndexFunc(errs, func(err error) bool { return err == nil })
	if won < 0 || errs[1-won] == nil || !strings.Contains(errs[1-won].Error(), "not there any more") {
		t.Fatalf("errors %v", errs)
	}
	if listed, _ := made(t, work, path); listed {
		t.Fatal("the worktree is still listed")
	}
	if branches := git(t, work, "branch", "--list", "twice"); branches != "" {
		t.Fatalf("the branch is left: %q", branches)
	}
}
