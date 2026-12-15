// Package guard keeps a panic in one piece of the host's work from ending the
// host. Go's runtime ends the whole process on a panic in any goroutine that
// does not recover it, and with it every session the host runs: a request's
// own panic is recovered by the API, but not one in a goroutine the request,
// a watcher or a poller started.
package guard

import (
	"context"
	"fmt"
	"log"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

var logger atomic.Pointer[log.Logger]

// SetLog sets where a recovered panic is said: the host's log. Until it is
// set, Go's standard logger.
func SetLog(l *log.Logger) { logger.Store(l) }

// Go runs f in a goroutine of its own. A panic in f is logged, with its stack,
// and ends that goroutine only. name says what the goroutine does.
func Go(name string, f func()) {
	go func() {
		defer Recover(name)
		f()
	}()
}

// Recover, deferred first in a goroutine, does for it what Go does. Deferred
// first, it runs last, so the goroutine's own deferred work (a WaitGroup's
// Done, a channel closed) is still done as the panic unwinds.
func Recover(name string) {
	if p := recover(); p != nil {
		say(name, p)
	}
}

// Do runs f. A panic in f is logged, with its stack, and returned as an
// error, for work that has someone to answer.
func Do(name string, f func()) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = Recovered(name, p)
		}
	}()
	f()
	return nil
}

// Recovered logs p, a panic recovered in name, with its stack, and gives it
// as an error, for a caller that recovers it itself and has someone to tell.
func Recovered(name string, p any) error {
	say(name, p)
	return fmt.Errorf("%s: internal error: %v", name, p)
}

// What Loop waits before running work again after a panic: loopWait, twice
// as long each time after, up to loopWaitMost, at most loopRestarts times.
// Variables so that a test need not wait.
var (
	loopWait     = time.Second
	loopWaitMost = time.Minute
	loopRestarts = 5
)

var (
	stoppedMu sync.Mutex
	stopped   []string
)

// Loop runs run, work that goes on until ctx ends: a watcher, a poller. A
// panic in it is logged, and run is started again after a wait, so that the
// feature it is does not stop without a word. After loopRestarts panics it is
// left stopped, and Stopped names it. Loop returns when run returns without a
// panic, when ctx ends, or when it gives up.
func Loop(ctx context.Context, name string, run func(context.Context)) {
	wait := loopWait
	for restarts := 0; ; restarts++ {
		if Do(name, func() { run(ctx) }) == nil || ctx.Err() != nil {
			return
		}
		if restarts == loopRestarts {
			current().Printf("%s stopped for good after %d restarts; it runs again when the host starts again", name, loopRestarts)
			stoppedMu.Lock()
			stopped = append(stopped, name)
			stoppedMu.Unlock()
			return
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
		wait = min(wait*2, loopWaitMost)
	}
}

// Stopped names the work Loop gave up on, which no longer runs until the
// host starts again.
func Stopped() []string {
	stoppedMu.Lock()
	defer stoppedMu.Unlock()
	return slices.Clone(stopped)
}

func current() *log.Logger {
	if l := logger.Load(); l != nil {
		return l
	}
	return log.Default()
}

func say(name string, p any) {
	current().Printf("panic in %s, recovered: %v\n%s", name, p, debug.Stack())
}
