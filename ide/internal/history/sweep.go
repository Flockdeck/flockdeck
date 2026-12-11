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
	// sweepQuiet is the most: a checkout where nothing changes is swept half
	// as often each time, down to this.
	sweepQuiet = 2 * time.Minute
	// maxSwept is how many changed files one sweep of a checkout keeps. The
	// rest wait for the next sweep, so a large change is not read at once.
	maxSwept = 20
)

// Sweep asks which tracked files of dir differ from the commit and keeps,
// as Changed does, those that changed since the last sweep. The watcher sees
// only the folders a client has open; this finds a change made anywhere in
// the checkout, as by a shell. It says whether it found a change.
func (b *Book) Sweep(dir string) bool {
	b.mu.Lock()
	busy := b.gitBusyLocked(dir)
	b.mu.Unlock()
	if busy {
		return true
	}
	b.sweepCommits(dir)
	now, err := b.o.Source.Modified(dir)
	if err != nil {
		return false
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
	return len(changed) > 0
}

// sweepPlan is when a checkout is next swept, and how long it waits after.
type sweepPlan struct {
	next  time.Time
	every time.Duration
}

// nudgeLocked has dir swept at the next round, and its waits start again from
// the shortest: something is changing there. The caller holds b.mu.
func (b *Book) nudgeLocked(dir string) {
	if p := b.plans[dir]; p != nil {
		p.next, p.every = time.Time{}, sweepEvery
	}
}

// sweepDue sweeps those of open that are due, and plans their next sweeps:
// sooner when a sweep found a change or a session's shell command is running
// there, later when not.
func (b *Book) sweepDue(open []string) {
	for _, dir := range open {
		b.mu.Lock()
		p := b.plans[dir]
		if p == nil {
			p = &sweepPlan{every: sweepEvery}
			b.plans[dir] = p
		}
		due := !b.o.Now().Before(p.next)
		b.mu.Unlock()
		if !due {
			continue
		}
		found := b.Sweep(dir)
		b.mu.Lock()
		now := b.o.Now()
		shell := slices.ContainsFunc(b.shells[dir], func(r shellRun) bool { return !now.After(r.until()) })
		if found || shell {
			p.every = sweepEvery
		} else {
			p.every = min(2*p.every, sweepQuiet)
		}
		p.next = now.Add(p.every)
		b.mu.Unlock()
	}
	b.mu.Lock()
	for dir := range b.plans {
		if !slices.Contains(open, dir) {
			delete(b.plans, dir)
			delete(b.swept, dir)
			delete(b.reflogSeen, dir)
		}
	}
	for dir := range b.shells {
		if !slices.Contains(open, dir) {
			delete(b.shells, dir)
		}
	}
	// A checkout's last git run matters only for gitFor after it.
	for dir, till := range b.gitTill {
		if !b.o.Now().Before(till) {
			delete(b.gitTill, dir)
		}
	}
	b.mu.Unlock()
}

// SweepEach sweeps the folders dirs returns until ctx ends, each when it is
// due. A round waits at least sweepEvery, and twenty times as long as the
// last round took, so that sweeping takes at most a twentieth of the time.
func (b *Book) SweepEach(ctx context.Context, dirs func() []string) {
	wait := sweepEvery
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		start := time.Now()
		b.sweepDue(dirs())
		wait = max(sweepEvery, 20*time.Since(start))
	}
}
