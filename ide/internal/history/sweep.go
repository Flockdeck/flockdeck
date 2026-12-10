package history

import (
	"context"
	"maps"
	"slices"
	"time"
)

const (
	// sweepEvery is the least time between sweeps of the open checkouts.
	sweepEvery = 15 * time.Second
	// maxSwept is how many changed files one sweep of a checkout keeps. The
	// rest wait for the next sweep, so a large change is not read at once.
	maxSwept = 20
)

// Sweep asks which tracked files of dir differ from the commit and keeps,
// as Changed does, those that changed since the last sweep. The watcher sees
// only the folders a client has open; this finds a change made anywhere in
// the checkout, as by a shell.
func (b *Book) Sweep(dir string) {
	b.mu.Lock()
	busy := b.gitBusyLocked(dir)
	b.mu.Unlock()
	if busy {
		return
	}
	b.sweepCommits(dir)
	now, err := b.o.Source.Modified(dir)
	if err != nil {
		return
	}
	b.mu.Lock()
	before := b.swept[dir]
	seen := map[string]string{}
	var changed []string
	for _, rel := range slices.Sorted(maps.Keys(now)) {
		switch {
		case before[rel] == now[rel]:
			seen[rel] = now[rel]
		case len(changed) < maxSwept:
			changed = append(changed, rel)
			seen[rel] = now[rel]
		}
	}
	b.swept[dir] = seen
	b.mu.Unlock()
	if len(changed) > 0 {
		b.Changed(dir, changed)
	}
}

// SweepEach sweeps each folder dirs returns until ctx ends. A round waits at
// least sweepEvery, and twenty times as long as the last round took, so that
// sweeping takes at most a twentieth of the time.
func (b *Book) SweepEach(ctx context.Context, dirs func() []string) {
	wait := sweepEvery
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		start := time.Now()
		open := dirs()
		for _, dir := range open {
			b.Sweep(dir)
		}
		b.mu.Lock()
		for dir := range b.swept {
			if !slices.Contains(open, dir) {
				delete(b.swept, dir)
				delete(b.reflogSeen, dir)
			}
		}
		b.mu.Unlock()
		wait = max(sweepEvery, 20*time.Since(start))
	}
}
