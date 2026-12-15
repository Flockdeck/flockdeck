package files

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// With no checkout held there is nothing to poll, and the watcher does not
// wake every second for it: a host left running with no window open woke 60
// times a minute. Held again, it polls and tells what changed meanwhile.
func TestAWatcherWithNothingHeldSleepsUntilACheckoutIs(t *testing.T) {
	dir := t.TempDir()
	told := make(chan []string, 16)
	w := NewWatcher(func(e proto.FilesChanged) { told <- e.Paths })
	waits := make(chan struct{}, 1024)
	w.after = func(time.Duration) <-chan time.Time {
		waits <- struct{}{}
		return time.After(time.Millisecond)
	}
	c := proto.CheckoutParams{ProjectID: "p"}
	held, release := context.WithCancel(context.Background())
	w.Watch(c, dir, held)
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { w.Run(ctx); close(ran) }()
	defer func() { cancel(); <-ran }()

	<-waits
	release()
	time.Sleep(100 * time.Millisecond) // a poll under way ends
	for len(waits) > 0 {
		<-waits
	}
	select {
	case <-waits:
		t.Fatal("with no checkout held the watcher still waits to poll again")
	case <-time.After(300 * time.Millisecond):
	}

	put(t, dir, "a.txt", "made while no one watched")
	w.Watch(c, dir, context.Background())
	select {
	case paths := <-told:
		if !slices.Contains(paths, "a.txt") {
			t.Fatalf("held again, the watcher told %v", paths)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("held again, the watcher never told of the change")
	}
}
