package files

import (
	"context"
	"github.com/jmwri/flockdeck/ide/proto"
	"slices"
	"testing"
	"time"
)

// One poll slowed by a busy moment does not stop the watcher looking for
// longer than maxPollWait, and the waits come back down as the polls do.
// Polls that stay slow are still waited longer for, and under overload
// looking takes at most a third of the time.
func TestThePollWaitFollowsTheDiskNotOneSlowPoll(t *testing.T) {
	var p pace
	for range 20 {
		if w := p.next(10 * time.Millisecond); w != pollEvery {
			t.Fatalf("after fast polls the wait is %v, want %v", w, pollEvery)
		}
	}
	if w := p.next(4800 * time.Millisecond); w > maxPollWait {
		t.Fatalf("after one poll of 4.8 s the wait is %v, past %v", w, maxPollWait)
	}
	var back int
	for back = 1; p.next(10*time.Millisecond) > pollEvery; back++ {
		if back == 20 {
			t.Fatal("the wait did not come back to pollEvery after 20 fast polls")
		}
	}

	var slow pace
	var w time.Duration
	for range 20 {
		w = slow.next(500 * time.Millisecond)
	}
	if w < 4500*time.Millisecond || w > 5*time.Second {
		t.Errorf("after steady polls of 500 ms the wait is %v, want about 5 s", w)
	}
	var over pace
	for range 20 {
		w = over.next(8 * time.Second)
	}
	if took := 8 * time.Second; took*3 > took+w {
		t.Errorf("after steady polls of 8 s the wait is %v: looking takes over a third of the time", w)
	}
}

// A change made after a slow poll is told by the next poll, which starts no
// later than maxPollWait after it: one poll that took 4.8 s once kept every
// change from the windows for 48 s.
func TestAChangeAfterASlowPollIsToldWithinTheCap(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "a.txt", "a")
	told := make(chan []string, 16)
	w := NewWatcher(func(e proto.FilesChanged) { told <- e.Paths })
	w.Watch(proto.CheckoutParams{ProjectID: "p"}, dir, context.Background())

	// Run's clock moves only while it polls, by took: it reads the clock
	// before and after each poll. The test ticks each wait itself.
	var clock time.Time
	var took time.Duration
	reads := 0
	w.now = func() time.Time {
		if reads++; reads%2 == 0 {
			clock = clock.Add(took)
		}
		return clock
	}
	waits := make(chan time.Duration)
	tick := make(chan time.Time)
	w.after = func(d time.Duration) <-chan time.Time {
		waits <- d
		return tick
	}
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { w.Run(ctx); close(ran) }()
	defer func() { cancel(); <-ran }()
	poll := func(d time.Duration) time.Duration {
		took = d
		tick <- clock
		return <-waits // the wait Run chose after the poll
	}
	<-waits
	for range 5 {
		poll(10 * time.Millisecond)
	}
	if wait := poll(4800 * time.Millisecond); wait > maxPollWait {
		t.Fatalf("after a poll of 4.8 s the next is %v away, past %v", wait, maxPollWait)
	}
	put(t, dir, "b.txt", "b")
	poll(10 * time.Millisecond)
	select {
	case paths := <-told:
		if !slices.Contains(paths, "b.txt") {
			t.Fatalf("the poll after told %v", paths)
		}
	default:
		t.Fatal("the poll after the slow one did not tell of the change")
	}
}
