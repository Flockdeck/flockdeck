package limit

import (
	"context"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// clock is a test clock whose scheduled call runs only when the test says.
type clock struct {
	now   time.Time
	at    time.Time
	f     func()
	calls []proto.Limits
}

type timer struct{ c *clock }

func (t timer) Stop() bool { t.c.f = nil; return true }

func newTracker() (*Tracker, *clock) {
	c := &clock{now: time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)}
	t := New(Options{
		Now:     func() time.Time { return c.now },
		Changed: func(l proto.Limits) { c.calls = append(c.calls, l) },
		AfterFunc: func(d time.Duration, f func()) Timer {
			c.at, c.f = c.now.Add(d), f
			return timer{c}
		},
	})
	return t, c
}

// passTo moves the clock to at and runs the scheduled call if it is due.
func (c *clock) passTo(at time.Time) {
	c.now = at
	if f := c.f; f != nil && !c.at.After(at) {
		c.f = nil
		f()
	}
}

// A window at 100% limits the sign-in until it resets, and then it is free
// again on its own; a window below 100% or one already past limits nothing.
func TestAWindowAtAHundredLimitsUntilItResets(t *testing.T) {
	tr, c := newTracker()
	resets := c.now.Add(3 * time.Hour)
	tr.Windows([]proto.UsageWindow{{Name: "five_hour", Percent: 99, ResetsAt: resets.Unix()}})
	if l := tr.State(); l.Limited {
		t.Fatalf("limited at 99%%: %+v", l)
	}
	tr.Windows([]proto.UsageWindow{{Name: "five_hour", Percent: 100, ResetsAt: c.now.Add(-time.Minute).Unix()}})
	if l := tr.State(); l.Limited {
		t.Fatalf("limited by a window that has reset: %+v", l)
	}
	tr.Windows([]proto.UsageWindow{
		{Name: "five_hour", Percent: 100, ResetsAt: resets.Unix()},
		{Name: "seven_day", Percent: 40, ResetsAt: c.now.Add(72 * time.Hour).Unix()},
	})
	want := proto.Limits{Limited: true, Reason: proto.LimitUsage, ResetsAt: resets.Unix()}
	if l := tr.State(); l != want {
		t.Fatalf("state = %+v, want %+v", l, want)
	}
	c.passTo(resets)
	if l := tr.State(); l.Limited {
		t.Fatalf("still limited after the reset: %+v", l)
	}
	if len(c.calls) != 2 || c.calls[0] != want || c.calls[1].Limited {
		t.Errorf("told %+v", c.calls)
	}
}

// A turn that ran into a limit limits the sign-in with no known reset until
// a turn ends well, or until the status line says when it resets.
func TestATurnThatRanOutLimitsUntilOneEndsWell(t *testing.T) {
	tr, c := newTracker()
	tr.Hit(proto.LimitRate)
	if l := tr.State(); l != (proto.Limits{Limited: true, Reason: proto.LimitRate}) {
		t.Fatalf("state = %+v", l)
	}
	tr.Clear()
	if l := tr.State(); l.Limited {
		t.Fatalf("limited after a turn ended well: %+v", l)
	}

	tr.Hit(proto.LimitRate)
	resets := c.now.Add(2 * time.Hour)
	tr.Windows([]proto.UsageWindow{{Name: "seven_day", Percent: 100, ResetsAt: resets.Unix()}})
	if l := tr.State(); l != (proto.Limits{Limited: true, Reason: proto.LimitRate, ResetsAt: resets.Unix()}) {
		t.Fatalf("state = %+v", l)
	}
	// Claude Code drops a window once it has reset.
	tr.Windows(nil)
	c.passTo(resets)
	if l := tr.State(); l.Limited {
		t.Fatalf("still limited after the reset: %+v", l)
	}
}

// A Watch window hears limits.changed, so it may read limits.get too: the
// state holds no secret.
func TestAWatchWindowReadsTheLimit(t *testing.T) {
	tr, _ := newTracker()
	tr.Hit(proto.LimitBilling)
	srv := api.New(api.Options{})
	Register(srv, tr, nil)
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	var got proto.Limits
	if e := watch.Call("limits.get", proto.Empty{}, &got); e != nil || !got.Limited {
		t.Errorf("limits.get from a Watch window: %+v %v", got, e)
	}
}

// A limit restored after a restart lasts until its reset time, then ends on
// its own; one with no reset time lasts until a turn ends well.
func TestARestoredLimitLastsUntilItsReset(t *testing.T) {
	tr, c := newTracker()
	at := c.now.Add(2 * time.Hour)
	tr.Restore(proto.LimitRate, at.Unix())
	if got := tr.State(); !got.Limited || got.Reason != proto.LimitRate || got.ResetsAt != at.Unix() {
		t.Fatalf("restored: %+v", got)
	}
	c.passTo(at)
	if got := tr.State(); got.Limited {
		t.Errorf("after the reset: %+v", got)
	}
	tr.Restore(proto.LimitBilling, 0)
	if got := tr.State(); !got.Limited || got.ResetsAt != 0 {
		t.Errorf("with no reset time: %+v", got)
	}
	tr.Clear()
	if got := tr.State(); got.Limited {
		t.Errorf("after a turn that ended well: %+v", got)
	}
}

// A limit ends within recheck of the computer waking past its reset time: the
// timer counts only the time the host ran, so it cannot wait for the reset.
func TestALimitEndsSoonAfterWakingPastItsReset(t *testing.T) {
	tr, c := newTracker()
	resets := c.now.Add(3 * time.Hour)
	tr.Windows([]proto.UsageWindow{{Name: "five_hour", Percent: 100, ResetsAt: resets.Unix()}})
	if wait := c.at.Sub(c.now); wait > recheck {
		t.Fatalf("the timer waits %s", wait)
	}
	// The computer slept for eight hours; the timer fires a recheck after
	// waking, still before its reset time had it counted the sleep.
	c.now = c.now.Add(8 * time.Hour)
	c.passTo(c.now.Add(recheck))
	if l := tr.State(); l.Limited {
		t.Fatalf("still limited after waking past the reset: %+v", l)
	}
	if len(c.calls) != 2 || c.calls[1].Limited {
		t.Errorf("told %+v", c.calls)
	}
}

// Credit that ran out has no reset time, and with every session moved off
// Anthropic no turn ends well to clear it: an Owner ends it, and every
// window hears so, as do the sessions that ran into it. A Watch window may
// not.
func TestAnOwnerEndsALimitWithNoResetTime(t *testing.T) {
	tr, c := newTracker()
	tr.Hit(proto.LimitBilling)
	srv := api.New(api.Options{})
	sessions := 0
	Register(srv, tr, func() { sessions++ })
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	var got proto.Limits
	if e := watch.Call("limits.clear", proto.Empty{}, &got); e == nil {
		t.Fatalf("a Watch window ended the limit: %+v", got)
	}
	if !tr.State().Limited {
		t.Fatal("the limit ended on a Watch window's call")
	}
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	if e := owner.Call("limits.clear", proto.Empty{}, &got); e != nil || got.Limited {
		t.Fatalf("limits.clear from an Owner: %+v %v", got, e)
	}
	if last := c.calls[len(c.calls)-1]; last.Limited {
		t.Errorf("windows were last told %+v", last)
	}
	if sessions != 1 {
		t.Errorf("the sessions were told of %d clears, want the Owner's one", sessions)
	}
}

// A panic as a limit ends, such as in what hears of it, is recovered: the
// timer runs reset in a goroutine of its own.
func TestAPanicAsALimitEndsIsRecovered(t *testing.T) {
	tr, c := newTracker()
	tr.o.Changed = func(l proto.Limits) {
		if !l.Limited {
			panic("changed")
		}
	}
	tr.Windows([]proto.UsageWindow{{Percent: 100, ResetsAt: c.now.Add(30 * time.Second).Unix()}})
	c.now = c.now.Add(time.Minute)
	c.f()
	if tr.State().Limited {
		t.Error("the limit did not end")
	}
}

// Those waiting on a limit are told once it ends, by its reset time after a
// sleep too, and not while it lasts or as it begins.
func TestTheEndOfALimitIsToldOnce(t *testing.T) {
	tr, c := newTracker()
	ended := make(chan struct{}, 4)
	tr.Ended(func() { ended <- struct{}{} })
	tr.Hit(proto.LimitUsage)
	tr.Windows([]proto.UsageWindow{{Name: "five_hour", Percent: 100, ResetsAt: c.now.Add(3 * time.Hour).Unix()}})
	c.passTo(c.now.Add(recheck))
	select {
	case <-ended:
		t.Fatal("told of an end while the limit lasts")
	case <-time.After(50 * time.Millisecond):
	}
	c.now = c.now.Add(8 * time.Hour)
	c.passTo(c.now.Add(recheck))
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("not told the limit ended")
	}
	tr.Clear()
	select {
	case <-ended:
		t.Fatal("told again with nothing limited")
	case <-time.After(50 * time.Millisecond):
	}
}
