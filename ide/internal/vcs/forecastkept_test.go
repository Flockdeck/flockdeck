package vcs

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/gitx"
)

// countSnapshots makes snapshotTree record the trees it is asked about, and
// returns what takes the list so far.
func countSnapshots(t *testing.T) (taken func() []string) {
	var mu sync.Mutex
	var made []string
	snapshotTree = func(ctx context.Context, dir string, s *gitx.Scratch, base string, dirty bool) (gitx.Snap, error) {
		mu.Lock()
		made = append(made, filepath.Clean(dir))
		mu.Unlock()
		return gitx.Snapshot(ctx, dir, s, base, dirty)
	}
	t.Cleanup(func() { snapshotTree = gitx.Snapshot })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := made
		made = nil
		slices.Sort(out)
		return out
	}
}

// A tree's snapshot is kept while nothing it holds can have changed, and made
// again after any change: an edit, an edit again to a file already changed,
// staging, a checkout, a commit, a git command run elsewhere, and the project
// folder's own commit moving. The forecast says the same as a new one each
// time.
func TestAKeptSnapshotIsMadeAgainAfterEveryChange(t *testing.T) {
	main, side := branched(t) // side changes a.txt, committed
	main, side = filepath.Clean(main), filepath.Clean(side)
	taken := countSnapshots(t)
	k := newKept()
	t.Cleanup(func() {
		for c, r := range k.repos {
			k.drop(c, r)
		}
	})
	// forecast returns the trees the kept forecast snapshotted.
	forecast := func() []string {
		t.Helper()
		trees, keys, err := worktreesKeyed(ctx, main, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := k.forecast(ctx, main, trees, keys)
		if err != nil {
			t.Fatal(err)
		}
		made := taken()
		fresh, _, err := Forecast(ctx, main, trees)
		taken()
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(fresh) || len(got) > 0 && !slices.Equal(got[0].Files, fresh[0].Files) {
			t.Fatalf("kept forecast %+v, a new one %+v", got, fresh)
		}
		return made
	}
	forecast()
	for _, step := range []struct {
		name   string
		change func()
		again  []string // the trees snapshotted again
	}{
		{"nothing", func() {}, nil},
		{"an edit", func() { write(t, side, "b.txt", "new\n") }, []string{side}},
		{"an edit again to a changed file", func() { write(t, side, "b.txt", "newer, and longer\n") }, []string{side}},
		{"staging", func() { git(t, side, "add", "b.txt") }, []string{side}},
		{"a commit", func() { git(t, side, "commit", "-q", "-m", "b") }, []string{side}},
		{"a checkout", func() { git(t, side, "checkout", "-q", "--detach", "HEAD~1") }, []string{side}},
		{"a git command run elsewhere", func() { git(t, side, "update-index", "--assume-unchanged", "a.txt") }, []string{side}},
		{"an edit in the project folder", func() { write(t, main, "a.txt", "main too\n") }, []string{main}},
		{"the project folder's commit", func() { git(t, main, "commit", "-q", "-a", "-m", "main") }, []string{main, side}},
	} {
		if got := forecast(); got != nil {
			t.Errorf("before %s, with nothing changed, snapshotted %q again", step.name, got)
		}
		step.change()
		want := step.again
		slices.Sort(want)
		if got := forecast(); !slices.Equal(got, want) {
			t.Errorf("after %s, snapshotted %q again, want %q", step.name, got, want)
		}
	}
}

// Only keptRepos repositories keep a scratch store, and one not used for
// keptFor gives its up.
func TestKeptStoresAreBounded(t *testing.T) {
	k := newKept()
	t.Cleanup(func() {
		for c, r := range k.repos {
			k.drop(c, r)
		}
	})
	var first *keptRepo
	for i := range keptRepos + 1 {
		main, _ := branched(t)
		trees, keys, err := worktreesKeyed(ctx, main, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := k.forecast(ctx, main, trees, keys); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			common, _ := gitx.CommonDir(main)
			first = k.repos[common]
		}
		k.now = func() time.Time { return time.Now().Add(time.Duration(i) * time.Second) }
	}
	if len(k.repos) != keptRepos || !first.gone || first.scratch != nil {
		t.Errorf("%d stores kept, the first gone %v", len(k.repos), first.gone)
	}
	k.now = func() time.Time { return time.Now().Add(keptFor + time.Hour) }
	main, _ := branched(t)
	trees, keys, _ := worktreesKeyed(ctx, main, nil, "")
	if _, _, err := k.forecast(ctx, main, trees, keys); err != nil {
		t.Fatal(err)
	}
	if len(k.repos) != 1 {
		t.Errorf("%d stores kept after the others were left unused, want this one", len(k.repos))
	}
}
