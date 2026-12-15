package vcs

import (
	"context"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/guard"
)

const (
	// slowStatus is how long a status takes before the checkout's index is
	// refreshed. Git reads again every file whose stat data the index no
	// longer matches, on every status, until something writes the index; a
	// branch switch or a build that touches thousands of files makes each
	// status several times slower. Flockdeck's own statuses never write it,
	// so as not to take the index lock under an agent's commit (see gitx).
	slowStatus = time.Second
	// refreshAgain is the least time between two refreshes of one checkout,
	// so that a lock someone else keeps is not tried on every status.
	refreshAgain = time.Minute
)

// Quiet says whether nothing may be using a checkout's index: no session
// there is at work, and no git command of the host's is running there.
type Quiet func(dir string) bool

// RefreshIndexWhen turns on the refresh of a checkout's index after a slow
// status, done only while quiet says the checkout is quiet. Until it is
// called no index is refreshed.
func RefreshIndexWhen(quiet Quiet) {
	refresh.mu.Lock()
	defer refresh.mu.Unlock()
	refresh.quiet = quiet
}

var refresh = newIndexRefresh(gitx.RefreshIndex, time.Now)

// indexRefresh refreshes a checkout's index once after a slow status, while
// the checkout is quiet. A refresh that fails, the index lock being held
// included, is let go: the next slow status after refreshAgain tries again.
type indexRefresh struct {
	run func(ctx context.Context, dir string) error
	now func() time.Time

	mu    sync.Mutex
	quiet Quiet
	tried map[string]time.Time // when each checkout's last refresh began
}

func newIndexRefresh(run func(context.Context, string) error, now func() time.Time) *indexRefresh {
	return &indexRefresh{run: run, now: now, tried: map[string]time.Time{}}
}

// after is told how long a status of dir took, and starts a refresh when it
// was slow and dir is quiet, and says whether it did. done, when not nil, is
// called once a refresh it started has ended.
func (r *indexRefresh) after(ctx context.Context, dir string, took time.Duration, done func()) (started bool) {
	if took < slowStatus {
		return false
	}
	r.mu.Lock()
	quiet, last := r.quiet, r.tried[dir]
	now := r.now()
	if quiet == nil || !last.IsZero() && now.Sub(last) < refreshAgain {
		r.mu.Unlock()
		return false
	}
	r.tried[dir] = now
	r.mu.Unlock()
	if !quiet(dir) {
		// Not tried after all: a quiet checkout's next slow status may.
		r.mu.Lock()
		if r.tried[dir] == now {
			if last.IsZero() {
				delete(r.tried, dir)
			} else {
				r.tried[dir] = last
			}
		}
		r.mu.Unlock()
		return false
	}
	go func() {
		defer guard.Recover("refreshing a checkout's index")
		_ = r.run(context.WithoutCancel(ctx), dir)
		if done != nil {
			done()
		}
	}()
	return true
}
