package files

import (
	"context"
	"sync"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// connEnd is a window's connection context that counts what waits on its
// end: context.AfterFunc asks a context with an AfterFunc of its own.
type connEnd struct {
	context.Context
	mu      sync.Mutex
	waiting int
}

func newConnEnd(t *testing.T) *connEnd {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &connEnd{Context: ctx}
}

func (c *connEnd) AfterFunc(func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting++
	stopped := false
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		if stopped {
			return false
		}
		stopped, c.waiting = true, c.waiting-1
		return true
	}
}

// Value hides the context underneath, so that AfterFunc is asked.
func (*connEnd) Value(any) any { return nil }

func (c *connEnd) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waiting
}

// A window asks to watch its checkout each time it shows it. Open for days,
// it holds the checkout once, and waits on its own end once, however many
// times it asked.
func TestAWindowThatWatchesAgainHoldsItsCheckoutOnce(t *testing.T) {
	dir := t.TempDir()
	w := NewWatcher(func(proto.FilesChanged) {})
	c := proto.CheckoutParams{ProjectID: "p"}
	conn := newConnEnd(t)
	for range 100 {
		w.Watch(c, dir, conn)
	}
	w.mu.Lock()
	held := len(w.trees[c].holders)
	w.mu.Unlock()
	if held != 1 || conn.count() != 1 {
		t.Errorf("watched 100 times by one window: %d holders, %d waits on its end", held, conn.count())
	}
}

// A checkout no longer watched, as when its project is forgotten or its
// worktree removed, stops waiting on the end of the windows that held it.
func TestACheckoutLetGoStopsWaitingOnItsWindows(t *testing.T) {
	dir := t.TempDir()
	w := NewWatcher(func(proto.FilesChanged) {})
	conn := newConnEnd(t)
	w.Watch(proto.CheckoutParams{ProjectID: "p"}, dir, conn)
	w.Watch(proto.CheckoutParams{ProjectID: "p", Checkout: dir}, dir, conn)
	w.Forget("p")
	if n := conn.count(); n != 0 {
		t.Errorf("the project is forgotten, and %d waits on the window's end are left", n)
	}
}
