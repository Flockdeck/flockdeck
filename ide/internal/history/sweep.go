package history

import (
	"context"
	"maps"
	"slices"
	"strings"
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

// A checkout is swept as a whole. A project folder that holds repositories
// is swept one repository at a time, each on its own plan: a repository
// where something changes is swept every round, and one where nothing does
// waits longer each time, so a session at work in one of 30 repositories no
// longer has all 30 asked every round.

// sweepKey is what one plan sweeps: repository repo of the folder dir, or
// all of dir when repo is "".
type sweepKey struct{ dir, repo string }

// Sweep asks which tracked files of dir differ from the commit and keeps,
// as Changed does, those that changed since the last sweep. The watcher sees
// only the folders a client has open; this finds a change made anywhere in
// the checkout, as by a shell. It says whether it found a change.
func (b *Book) Sweep(dir string) bool {
	return len(b.sweep(dir, b.o.Source.Repos(dir), nil)) > 0
}

// sweep sweeps repos of dir, those of them only uses says to when it is not
// nil, or all of dir when repos is nil, and returns those that found a change:
// all of them while git runs in dir, whose changes Git keeps.
func (b *Book) sweep(dir string, repos []string, only func(repo string) bool) map[string]bool {
	units := repos
	if units == nil {
		units = []string{""}
	}
	if only != nil {
		units = slices.DeleteFunc(slices.Clone(units), func(r string) bool { return !only(r) })
	}
	found := map[string]bool{}
	if len(units) == 0 {
		return found
	}
	b.lock()
	busy := b.gitBusyLocked(dir)
	b.mu.Unlock()
	if busy {
		for _, r := range units {
			found[r] = true
		}
		return found
	}
	b.sweepCommits(dir)
	var changed []string
	for _, repo := range units {
		now, err := b.o.Source.Modified(dir, repo)
		if err != nil {
			continue
		}
		k := sweepKey{dir, repo}
		b.lock()
		before := b.swept[k]
		seen := map[string]string{}
		n := 0
		for _, rel := range slices.Sorted(maps.Keys(now)) {
			switch {
			case before[rel] == now[rel]:
				seen[rel] = now[rel]
			case n < maxSwept:
				changed = append(changed, rel)
				seen[rel] = now[rel]
				n++
			}
		}
		b.swept[k] = seen
		b.mu.Unlock()
		if n > 0 {
			found[repo] = true
		}
	}
	if len(changed) > 0 {
		b.Changed(dir, changed)
	}
	return found
}

// sweepPlan is when a checkout is next swept, and how long it waits after.
type sweepPlan struct {
	next  time.Time
	every time.Duration
}

// nudgeLocked has what holds rels of dir swept at the next round, and its
// waits start again from the shortest: something is changing there. In a
// folder of repositories that is the repositories holding rels, and none
// for rels nil, as a session's shell command starting says nothing of which
// repository it changes. The caller holds b.mu.
func (b *Book) nudgeLocked(dir string, rels []string) {
	nudge := func(repo string) {
		if p := b.plans[sweepKey{dir, repo}]; p != nil {
			p.next, p.every = time.Time{}, sweepEvery
		}
	}
	repos := b.repos[dir]
	if repos == nil {
		nudge("")
		return
	}
	for _, repo := range repos {
		if slices.ContainsFunc(rels, func(rel string) bool { return strings.HasPrefix(rel, repo+"/") }) {
			nudge(repo)
		}
	}
}

// sweepDue sweeps those of open that are due, and plans their next sweeps:
// sooner when a sweep found a change, later when not. A checkout where a
// session's shell command is running is swept every round too; in a folder of
// repositories that is no reason to sweep a repository where nothing changes,
// as a command can be running for minutes. It stops between checkouts once ctx
// is done, as the host waits for it before it stops.
func (b *Book) sweepDue(ctx context.Context, open []string) {
	for _, dir := range open {
		if ctx.Err() != nil {
			return
		}
		repos := b.o.Source.Repos(dir)
		units := repos
		if units == nil {
			units = []string{""}
		}
		b.lock()
		b.repos[dir] = repos
		due := map[string]bool{}
		for _, repo := range units {
			k := sweepKey{dir, repo}
			p := b.plans[k]
			if p == nil {
				p = &sweepPlan{every: sweepEvery}
				b.plans[k] = p
			}
			due[repo] = !b.o.Now().Before(p.next)
		}
		b.mu.Unlock()
		found := b.sweep(dir, repos, func(repo string) bool { return due[repo] })
		b.lock()
		now := b.o.Now()
		shell := repos == nil && slices.ContainsFunc(b.shells[dir], func(r shellRun) bool { return !now.After(r.until()) })
		for repo, d := range due {
			if !d {
				continue
			}
			p := b.plans[sweepKey{dir, repo}]
			if found[repo] || shell {
				p.every = sweepEvery
			} else {
				p.every = min(2*p.every, sweepQuiet)
			}
			p.next = now.Add(p.every)
		}
		// A repository that left the folder has nothing to sweep.
		for k := range b.plans {
			if k.dir == dir && !slices.Contains(units, k.repo) {
				delete(b.plans, k)
				delete(b.swept, k)
			}
		}
		b.mu.Unlock()
	}
	b.lock()
	for k := range b.plans {
		if !slices.Contains(open, k.dir) {
			delete(b.plans, k)
			delete(b.swept, k)
			delete(b.reflogSeen, k.dir)
			delete(b.repos, k.dir)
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
// While watching is open, dirs has nothing to return and no round starts: a
// host started at sign-in has none until a window opens a project.
func (b *Book) SweepEach(ctx context.Context, dirs func() []string, watching func() <-chan struct{}) {
	wait := sweepEvery
	for {
		select {
		case <-ctx.Done():
			return
		case <-watching():
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		start := time.Now()
		b.sweepDue(ctx, dirs())
		wait = max(sweepEvery, 20*time.Since(start))
	}
}
