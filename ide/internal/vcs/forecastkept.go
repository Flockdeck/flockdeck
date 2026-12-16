package vcs

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// The forecast copies each changed worktree into a scratch store, reading the
// checkout whole: about 3 s a tree of 100,000 files. A window lists the
// worktrees again within seconds of any file changing, mostly with the same
// trees unchanged, so each repository keeps its scratch store, and each tree
// its snapshot, as a few ids, while the tree's key (gitx.Status.Key) and the
// project folder's commit stay the same.
const (
	// keptRepos is how many repositories keep a scratch store; the one used
	// longest ago gives its up first.
	keptRepos = 8
	// keptFor is how long a store not used is kept.
	keptFor = 30 * time.Minute
	// freshAfter is how many snapshots a store takes before it is made anew,
	// which drops the objects of those no longer wanted.
	freshAfter = 64
)

// keptForecasts is the host's own.
var keptForecasts = newKept()

// kept is the scratch stores and snapshots kept, by the repository's common
// git directory.
type kept struct {
	mu    sync.Mutex
	repos map[string]*keptRepo
	now   func() time.Time
}

func newKept() *kept { return &kept{repos: map[string]*keptRepo{}, now: time.Now} }

// keptRepo is one repository's. busy is held by the forecast using it, and
// mu guards trees, which its snapshots, made a few at once, write.
type keptRepo struct {
	busy    sync.Mutex
	scratch *gitx.Scratch
	made    int
	used    time.Time
	gone    bool // dropped from kept: whoever holds it takes another
	// landed is the last forecast's landings in scratch, by base and head.
	// The merge order makes them one at a time, under busy.
	landed map[[2]string]landing
	mu     sync.Mutex
	trees  map[string]keptSnap
}

// landing is a branch's head merged onto a base (see gitx.MergedCommit).
type landing struct {
	commit string
	ok     bool
}

// keptSnap is a tree's snapshot and what it was made of.
type keptSnap struct {
	key, base string
	snap      gitx.Kept
}

// forecast is Forecast with the snapshots of trees whose keys have not moved
// since the last one kept again. read is what the list read of each tree,
// by path.
func (k *kept) forecast(ctx context.Context, root string, trees []proto.Worktree, read map[string]treeRead) ([]proto.Overlap, []proto.MergeOrder, error) {
	if len(trees) < 2 {
		return []proto.Overlap{}, []proto.MergeOrder{}, nil
	}
	common, err := gitx.CommonDir(root)
	if err != nil {
		return []proto.Overlap{}, []proto.MergeOrder{}, gitFailed(err)
	}
	r, err := k.take(common)
	if err != nil {
		return []proto.Overlap{}, []proto.MergeOrder{}, gitFailed(err)
	}
	defer k.give(r, trees)
	landed := map[[2]string]landing{}
	defer func() { r.landed = landed }()
	snap := func(ctx context.Context, t proto.Worktree, base string) (gitx.Snap, error) {
		return r.snapshot(ctx, t, base, read[t.Path].key)
	}
	// Commits are named by what they hold, and the store's commits by fixed
	// dates, so a landing of the same two commits is the same commit: the one
	// the last forecast made is still in the store.
	land := func(ctx context.Context, base, head string) (string, bool, error) {
		at := [2]string{base, head}
		l, ok := r.landed[at]
		if !ok {
			var err error
			if l.commit, l.ok, err = gitx.MergedCommit(ctx, root, r.scratch, base, head); err != nil {
				return "", false, err
			}
		}
		landed[at] = l
		return l.commit, l.ok, nil
	}
	return forecastIn(ctx, root, trees, read, r.scratch, snap, land)
}

// take is the repository's kept store, held until give, made if it has
// none. Stores unused for keptFor, and past keptRepos the ones used longest
// ago, are closed first, unless a forecast holds them.
func (k *kept) take(common string) (*keptRepo, error) {
	for {
		k.mu.Lock()
		now := k.now()
		for c, r := range k.repos {
			if c != common && now.Sub(r.used) > keptFor {
				k.drop(c, r)
			}
		}
		r := k.repos[common]
		if r == nil {
			for len(k.repos) >= keptRepos && k.dropOldest() {
				// Until there is room, or every store is in use.
			}
			r = &keptRepo{trees: map[string]keptSnap{}}
			k.repos[common] = r
		}
		r.used = now
		k.mu.Unlock()
		r.busy.Lock()
		if r.gone {
			r.busy.Unlock()
			continue
		}
		if r.scratch == nil {
			s, err := gitx.NewScratch(common)
			if err != nil {
				r.busy.Unlock()
				return nil, err
			}
			r.scratch, r.made, r.landed = s, 0, nil
		}
		return r, nil
	}
}

// give lets r go after a forecast of trees: the snapshots of trees no longer
// there are forgotten, and a store past freshAfter is closed, to be made
// anew by the next.
func (k *kept) give(r *keptRepo, trees []proto.Worktree) {
	defer r.busy.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	listed := map[string]bool{}
	for _, t := range trees {
		listed[t.Path] = true
	}
	for path := range r.trees {
		if !listed[path] {
			delete(r.trees, path)
		}
	}
	if r.made >= freshAfter {
		r.scratch.Close()
		r.scratch, r.trees = nil, map[string]keptSnap{}
	}
}

// drop closes r's store, if no forecast holds it, and forgets it. k.mu is
// held.
func (k *kept) drop(common string, r *keptRepo) bool {
	if !r.busy.TryLock() {
		return false
	}
	defer r.busy.Unlock()
	if r.scratch != nil {
		r.scratch.Close()
		r.scratch = nil
	}
	r.gone = true
	delete(k.repos, common)
	return true
}

// dropOldest drops the store used longest ago that no forecast holds, and
// says whether there was one. k.mu is held.
func (k *kept) dropOldest() bool {
	byAge := slices.SortedFunc(maps.Keys(k.repos), func(a, b string) int { return k.repos[a].used.Compare(k.repos[b].used) })
	for _, c := range byAge {
		if k.drop(c, k.repos[c]) {
			return true
		}
	}
	return false
}

// snapshot is the tree's snapshot: the one kept when its key and base are
// the ones it was made with, and otherwise a new one, kept when the tree has
// a key. A tree with no key is never kept.
func (r *keptRepo) snapshot(ctx context.Context, t proto.Worktree, base, key string) (gitx.Snap, error) {
	if key != "" {
		r.mu.Lock()
		was, ok := r.trees[t.Path]
		r.mu.Unlock()
		if ok && was.key == key && was.base == base {
			if s, err := gitx.Again(ctx, t.Path, r.scratch, was.snap); err == nil {
				return s, nil
			}
		}
	}
	s, err := snapshotTree(ctx, t.Path, r.scratch, base, t.Dirty > 0)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.made++
	if err == nil && key != "" {
		r.trees[t.Path] = keptSnap{key: key, base: base, snap: s.Keep()}
	} else {
		delete(r.trees, t.Path)
	}
	return s, err
}
