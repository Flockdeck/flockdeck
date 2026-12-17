package vcs

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// share runs one read at a time for each key. A caller that asks while one is
// running waits for it to end and then shares the next, which starts after
// every caller waiting on it asked, so each answer is as new as a run of its
// own would be. Every window and the phone read the same checkouts, and the
// reads run git: one answer serves them all.
type share[T any] struct {
	mu   sync.Mutex
	runs map[string]*shareRun[T] // the run going on for each key
}

type shareRun[T any] struct {
	ctx     context.Context
	run     func(context.Context) (T, error)
	done    chan struct{}
	res     T
	err     error
	next    *shareRun[T] // starts when this one ends, for those who asked meanwhile
	waiting int          // callers joined to this run after the one who made it
}

// get is run's answer for key. Callers that share a run get one answer, which
// none of them may change. run is not cancelled when ctx is, since others may
// be waiting on it; git's own timeout bounds it. A caller whose ctx ends first
// gets ctx's error.
func (s *share[T]) get(ctx context.Context, key string, run func(context.Context) (T, error)) (T, error) {
	s.mu.Lock()
	if s.runs == nil {
		s.runs = map[string]*shareRun[T]{}
	}
	r := s.runs[key]
	switch {
	case r == nil:
		r = newShareRun(ctx, run)
		s.runs[key] = r
		go s.start(key, r)
	case r.next == nil:
		r.next = newShareRun(ctx, run)
		r = r.next
	default:
		r = r.next
		r.waiting++
	}
	s.mu.Unlock()
	select {
	case <-r.done:
		return r.res, r.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

func newShareRun[T any](ctx context.Context, run func(context.Context) (T, error)) *shareRun[T] {
	return &shareRun[T]{ctx: context.WithoutCancel(ctx), run: run, done: make(chan struct{})}
}

func (s *share[T]) start(key string, r *shareRun[T]) {
	// A panic in the read is its callers' error; left to run, it ended the
	// host, and recovered without an answer it left them waiting for good.
	if err := guard.Do("a shared read", func() { r.res, r.err = r.run(r.ctx) }); err != nil {
		r.err = err
	}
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

// statusShare shares git status runs for each folder. Every window and the
// phone ask for the status of the checkout a session is changing, as the
// diff, stage and commit checks ask for its changes, and on a large
// repository each run takes a second or more of CPU for the same answer.
type statusShare struct{ share[proto.StatusResult] }

func newStatusShare() *statusShare { return &statusShare{} }

// get is run's answer for dir, as Status gives it for projectID.
func (s *statusShare) get(ctx context.Context, projectID, dir string, run func(context.Context) (proto.StatusResult, error)) (proto.StatusResult, error) {
	key := filepath.Clean(dir)
	res, err := s.share.get(ctx, key, run)
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return proto.StatusResult{Checkout: proto.Checkout{Path: key, ProjectID: projectID}, Changes: []proto.Change{}}, err
	}
	res.Checkout.ProjectID = projectID
	res.Changes = slices.Clone(res.Changes)
	return res, err
}
