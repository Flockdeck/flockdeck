// Package limit keeps whether the host's Anthropic sign-in has run out, and
// until when. Two things say so: a session's turn that ended on a rate,
// usage or billing limit, and the status line reporting a five-hour or
// seven-day window at 100%. Flockdeck only says so and asks; it never moves a
// session on its own.
package limit

import (
	"context"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Timer is a pending call that can be cancelled.
type Timer interface {
	Stop() bool
}

// Options configure a Tracker. Zero values take the defaults.
type Options struct {
	// Changed is told each new state. It must not call back into the Tracker.
	Changed func(proto.Limits)
	// Now is the clock. Default time.Now.
	Now func() time.Time
	// AfterFunc schedules the end of a limit. Default time.AfterFunc.
	AfterFunc func(time.Duration, func()) Timer
}

// Tracker is the sign-in's limit. It is safe for concurrent use.
type Tracker struct {
	o Options

	mu sync.Mutex
	// windows is when the last window the status line reported at 100%
	// resets; zero for none.
	windows time.Time
	// hit is a turn that ended on a limit, with its reason; resets is when,
	// if the status line said.
	hit    proto.LimitReason
	resets time.Time
	timer  Timer
	last   proto.Limits
	// ended are told each time a limit ends.
	ended []func()
}

// New returns a Tracker with nothing limited.
func New(o Options) *Tracker {
	if o.Changed == nil {
		o.Changed = func(proto.Limits) {}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.AfterFunc == nil {
		o.AfterFunc = func(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }
	}
	return &Tracker{o: o}
}

// Windows takes the limit windows the status line reports now. One at 100%
// limits the sign-in until it resets.
func (t *Tracker) Windows(windows []proto.UsageWindow) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.o.Now()
	var until time.Time
	for _, w := range windows {
		at := time.Unix(w.ResetsAt, 0)
		if w.Percent >= 100 && w.ResetsAt > 0 && at.After(now) && at.After(until) {
			until = at
		}
	}
	t.windows = until
	if t.hit != "" && !until.IsZero() {
		// The limit a turn ran into resets when the window does.
		t.resets = until
	}
	t.publish()
}

// Hit says a turn on Anthropic ended on a limit. It lasts until the reset
// the status line gives, or until a turn ends without one.
func (t *Tracker) Hit(reason proto.LimitReason) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hit = reason
	t.resets = t.windows
	t.publish()
}

// Restore takes a limit a turn ran into before the host restarted, with the
// reset time it had, zero for none known. It lasts as Hit's does.
func (t *Tracker) Restore(reason proto.LimitReason, resetsAt int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hit = reason
	t.resets = time.Time{}
	if resetsAt > 0 {
		t.resets = time.Unix(resetsAt, 0)
	}
	t.publish()
}

// Clear says a turn on Anthropic ended well, so the limit has passed.
func (t *Tracker) Clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hit, t.resets, t.windows = "", time.Time{}, time.Time{}
	t.publish()
}

// State is the limit now.
func (t *Tracker) State() proto.Limits {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.view()
}

// view is the state now. The caller holds t.mu.
func (t *Tracker) view() proto.Limits {
	now := t.o.Now()
	until := t.windows
	if t.hit != "" && t.resets.After(until) {
		until = t.resets
	}
	switch {
	case t.hit != "":
		l := proto.Limits{Limited: true, Reason: t.hit}
		if until.After(now) {
			l.ResetsAt = until.Unix()
		}
		return l
	case until.After(now):
		return proto.Limits{Limited: true, Reason: proto.LimitUsage, ResetsAt: until.Unix()}
	}
	return proto.Limits{}
}

// publish tells of a new state and schedules its end. The caller holds t.mu.
func (t *Tracker) publish() {
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	l := t.view()
	if l.ResetsAt > 0 {
		at := time.Unix(l.ResetsAt, 0)
		t.timer = t.o.AfterFunc(min(at.Sub(t.o.Now()), recheck), t.reset)
	}
	if t.last.Limited && !l.Limited {
		for _, f := range t.ended {
			go func() {
				defer guard.Recover("telling of a limit that ended")
				f()
			}()
		}
	}
	if l != t.last {
		t.last = l
		t.o.Changed(l)
	}
}

// recheck is the longest the timer waits before it looks at the clock again.
// The reset is a time by the clock, and a timer counts the time that passes
// while the host runs: on Linux and macOS not the time the computer sleeps,
// and not a clock set right. So a limit that reset in a night's sleep would
// stay until its timer caught up, hours after waking.
const recheck = time.Minute

// reset ends a limit whose reset time has come, and looks again in recheck
// at one whose reset time has not.
func (t *Tracker) reset() {
	// The timer runs this in a goroutine of its own.
	defer guard.Recover("ending a limit whose reset came")
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.o.Now()
	if !t.windows.After(now) {
		t.windows = time.Time{}
	}
	if t.hit != "" && !t.resets.IsZero() && !t.resets.After(now) {
		t.hit, t.resets = "", time.Time{}
	}
	t.publish()
}

// Register adds limits.get and limits.clear to srv. cleared, if set, is told
// after the person clears the limit, and may call back into t.
func Register(srv *api.Server, t *Tracker, cleared func()) {
	srv.Handle("limits.get", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Limits, error) {
		return t.State(), nil
	}))
	// A limit with no reset time, such as credit that ran out, otherwise
	// lasts until a turn on Anthropic ends well: with every session moved
	// off Anthropic, none does. The person says when it is over.
	srv.Handle("limits.clear", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Limits, error) {
		t.Clear()
		if cleared != nil {
			cleared()
		}
		return t.State(), nil
	}))
}

// Ended has f told, in a goroutine of its own, each time a limit ends: its
// reset time came, by the clock and so after a sleep too, or it was cleared.
// f may call back into the Tracker.
func (t *Tracker) Ended(f func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ended = append(t.ended, f)
}
