// Package daily runs work once a day for as long as the host runs.
package daily

import (
	"context"
	"time"
)

// Day is how long after work that was done it is done again.
const Day = 24 * time.Hour

// Run looks after first, and then every look, whether a day has passed since
// work was last done, and does it if so, until ctx ends. work reports whether
// it was done: work not done, as when the network is down, is tried again at
// the next look rather than a day later.
//
// The day is read from now, the wall clock: a timer does not count the time a
// Windows computer sleeps, so a laptop closed every night would otherwise go
// days between runs. A clock put back makes the work due.
func Run(ctx context.Context, now func() time.Time, first, look time.Duration, work func(context.Context) bool) {
	var last time.Time // when work was last done
	wait := first
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = look
		if since := now().Round(0).Sub(last); !last.IsZero() && since >= 0 && since < Day {
			continue
		}
		if work(ctx) {
			last = now().Round(0)
		}
	}
}
