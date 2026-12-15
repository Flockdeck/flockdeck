package vcs

import (
	"context"
	"path/filepath"
	"slices"
	"sync"

	"github.com/jmwri/flockdeck/ide/proto"
)

// statusShare runs one git status at a time for each folder. A caller that
// asks while one is running waits for it to end and then shares the next,
// which starts after every caller waiting on it asked, so each answer is as
// new as a run of its own would be. Every window, the phone and the diff,
// stage and commit checks ask for the status of the checkout a session is
// changing, and on a large repository each run takes a second or more of
// CPU for the same answer.
type statusShare struct {
	mu   sync.Mutex
	runs map[string]*statusRun // the run going on for each folder
}

type statusRun struct {
	ctx     context.Context
	run     func(context.Context) (proto.StatusResult, error)
	done    chan struct{}
	res     proto.StatusResult
	err     error
	next    *statusRun // starts when this one ends, for those who asked meanwhile
	waiting int        // callers joined to this run after the one who made it
}

func newStatusShare() *statusShare { return &statusShare{runs: map[string]*statusRun{}} }

// get is run's answer for dir, as Status gives it for projectID. run is not
// cancelled when ctx is, since others may be waiting on it; git's own
// timeout bounds it.
func (s *statusShare) get(ctx context.Context, projectID, dir string, run func(context.Context) (proto.StatusResult, error)) (proto.StatusResult, error) {
	key := filepath.Clean(dir)
	s.mu.Lock()
	r := s.runs[key]
	switch {
	case r == nil:
		r = s.newRun(ctx, run)
		s.runs[key] = r
		go s.start(key, r)
	case r.next == nil:
		r.next = s.newRun(ctx, run)
		r = r.next
	default:
		r = r.next
		r.waiting++
	}
	s.mu.Unlock()
	select {
	case <-r.done:
	case <-ctx.Done():
		return proto.StatusResult{Checkout: proto.Checkout{Path: key, ProjectID: projectID}, Changes: []proto.Change{}}, ctx.Err()
	}
	res := r.res
	res.Checkout.ProjectID = projectID
	res.Changes = slices.Clone(res.Changes)
	return res, r.err
}

func (s *statusShare) newRun(ctx context.Context, run func(context.Context) (proto.StatusResult, error)) *statusRun {
	return &statusRun{ctx: context.WithoutCancel(ctx), run: run, done: make(chan struct{})}
}

func (s *statusShare) start(key string, r *statusRun) {
	r.res, r.err = r.run(r.ctx)
	s.mu.Lock()
	if r.next != nil {
		s.runs[key] = r.next
		go s.start(key, r.next)
	} else {
		delete(s.runs, key)
	}
	s.mu.Unlock()
	close(r.done)
}
