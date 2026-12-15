package files

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// A watcher that panics once, here in telling of a change, is started again,
// as the host runs it, and tells of the changes after: in a goroutine of its
// own the panic ended the host, and recovered there without a restart it
// would have left every window without changes for good.
func TestAWatcherThatPanicsOnceKeepsReporting(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "a.txt", "a")
	told := make(chan []string, 16)
	var panicked atomic.Bool
	w := NewWatcher(func(e proto.FilesChanged) {
		if panicked.CompareAndSwap(false, true) {
			panic("a subscriber's bug")
		}
		told <- e.Paths
	})
	w.after = func(time.Duration) <-chan time.Time { return time.After(10 * time.Millisecond) }
	w.Watch(proto.CheckoutParams{ProjectID: "p"}, dir, context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { guard.Loop(ctx, "watching files", w.Run); close(ran) }()
	defer func() { cancel(); <-ran }()

	put(t, dir, "a.txt", "changed")
	for end := time.Now().Add(10 * time.Second); !panicked.Load(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the watcher never told of the first change")
		}
	}
	put(t, dir, "b.txt", "b")
	limit := time.After(20 * time.Second)
	for {
		select {
		case paths := <-told:
			if slices.Contains(paths, "b.txt") {
				if stopped := guard.Stopped(); len(stopped) != 0 {
					t.Errorf("stopped for good: %v", stopped)
				}
				return
			}
		case <-limit:
			t.Fatal("after its panic the watcher told of no change")
		}
	}
}
