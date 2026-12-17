package daily

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Work is done at the first look, again only once the clock says a day has
// passed, and at every look until it is done.
func TestWorkIsDoneOnceADayByTheClock(t *testing.T) {
	var mu sync.Mutex
	clock := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	runs, done := 0, true
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		Run(ctx, now, time.Millisecond, time.Millisecond, func(context.Context) bool {
			mu.Lock()
			defer mu.Unlock()
			runs++
			return done
		})
	}()
	defer func() { cancel(); <-stopped }()
	count := func() int { mu.Lock(); defer mu.Unlock(); return runs }
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for", what)
			}
		}
	}
	waitFor("the first run", func() bool { return count() == 1 })
	time.Sleep(20 * time.Millisecond)
	if n := count(); n != 1 {
		t.Fatalf("ran %d times within the day", n)
	}
	mu.Lock()
	clock, done = clock.Add(Day), false
	mu.Unlock()
	waitFor("a run not done tried again", func() bool { return count() >= 4 })
	mu.Lock()
	done = true
	mu.Unlock()
	before := count()
	waitFor("the run done", func() bool { return count() > before })
	time.Sleep(20 * time.Millisecond)
	after := count()
	time.Sleep(20 * time.Millisecond)
	if count() != after {
		t.Fatal("ran again within the day once done")
	}
}
