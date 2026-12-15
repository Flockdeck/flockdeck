package vcs

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// What moved is only told to windows, so with none open the watcher does not
// look: a host left running with no window open looked every two seconds.
// Once a window opens it looks again.
func TestTheRefWatcherWaitsForAWindow(t *testing.T) {
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
	var looks atomic.Int32
	w.live = func(string) bool { looks.Add(1); return true }
	w.projects["p"] = &refProject{root: t.TempDir(), trees: map[string]*refTree{}}
	window := make(chan struct{})
	w.connected = func() <-chan struct{} { return window }
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { w.Run(ctx); close(ran) }()
	defer func() { cancel(); <-ran }()

	time.Sleep(refPollEvery + refPollEvery/4)
	if n := looks.Load(); n != 0 {
		t.Fatalf("with no window open the watcher looked %d times", n)
	}
	close(window)
	for end := time.Now().Add(2 * refPollEvery); looks.Load() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("with a window open the watcher never looked")
		}
	}
}
