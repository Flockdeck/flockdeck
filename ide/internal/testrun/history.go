package testrun

// Each project's ended runs since the host started: when, how long, how they
// went, which tests failed and which were slowest.

import (
	"cmp"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// entryOf is an ended run as the history keeps it. The caller holds x.mu.
func entryOf(x *run, ended time.Time) proto.TestHistoryEntry {
	s := x.summary
	s.Counts = x.tree.counts()
	e := proto.TestHistoryEntry{
		Summary: s, Config: x.config, Started: x.started.UTC().Format(time.RFC3339),
		Elapsed: int(ended.Sub(x.started).Milliseconds()), Failed: []proto.TestRef{}, Slowest: []proto.TestRef{},
	}
	var tests []proto.TestRef
	for _, n := range x.tree.nodes {
		if n.Test == "" {
			continue
		}
		ref := proto.TestRef{Package: n.Package, Test: n.Test, Elapsed: n.Elapsed}
		tests = append(tests, ref)
		if n.State == proto.TestFailed {
			if len(e.Failed) == proto.MaxHistoryFailed {
				e.MoreFailed = true
				continue
			}
			e.Failed = append(e.Failed, proto.TestRef{Package: n.Package, Test: n.Test})
		}
	}
	slices.SortStableFunc(tests, func(a, b proto.TestRef) int { return cmp.Compare(b.Elapsed, a.Elapsed) })
	for _, t := range tests {
		if len(e.Slowest) == proto.MaxHistorySlowest || t.Elapsed == 0 {
			break
		}
		e.Slowest = append(e.Slowest, t)
	}
	return e
}

// remember puts an ended run first in its project's history.
func (r *Runner) remember(project string, e proto.TestHistoryEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := append([]proto.TestHistoryEntry{e}, r.history[project]...)
	r.history[project] = h[:min(len(h), proto.MaxTestHistory)]
}

// History is the project's ended runs, newest first.
func (r *Runner) History(project string) proto.TestHistory {
	r.mu.Lock()
	defer r.mu.Unlock()
	return proto.TestHistory{Runs: append([]proto.TestHistoryEntry{}, r.history[project]...)}
}
