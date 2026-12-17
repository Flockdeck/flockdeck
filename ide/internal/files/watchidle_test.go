package files

import (
	"context"
	"os"
	"path/filepath"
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

// The history sweep goes through Dirs, and woke every 15 s with none to go
// through on a host started at sign-in. Watching says when there are: from
// the first checkout watched, held or not, until its project is forgotten.
func TestWatchingSaysWhileACheckoutIsListed(t *testing.T) {
	w := NewWatcher(func(proto.FilesChanged) {})
	listed := func() bool {
		select {
		case <-w.Watching():
			return true
		default:
			return false
		}
	}
	if listed() {
		t.Fatal("watching with nothing watched")
	}
	held, release := context.WithCancel(context.Background())
	w.Watch(proto.CheckoutParams{ProjectID: "p"}, t.TempDir(), held)
	w.Watch(proto.CheckoutParams{ProjectID: "q"}, t.TempDir(), context.Background())
	release()
	if !listed() {
		t.Fatal("not watching with two checkouts listed, one held")
	}
	w.Forget("p")
	if !listed() {
		t.Fatal("not watching with one checkout still listed")
	}
	w.Forget("q")
	if listed() {
		t.Fatal("watching once every project was forgotten")
	}
}

// A checkout whose folder stays gone is dropped as Forget drops one, so the
// last of them leaves nothing listed: Watching stayed closed, and the next
// checkout watched closed it again, which panicked.
func TestWatchingEndsWhenTheLastCheckoutsFolderIsGone(t *testing.T) {
	tree := filepath.Join(t.TempDir(), "tree")
	put(t, tree, "a.txt", "a")
	w := NewWatcher(func(proto.FilesChanged) {})
	w.Watch(proto.CheckoutParams{ProjectID: "p", Checkout: tree}, tree, context.Background())
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	for range goneAfter {
		w.Poll()
	}
	select {
	case <-w.Watching():
		t.Fatal("watching once the only checkout's folder was gone")
	default:
	}
	w.Watch(proto.CheckoutParams{ProjectID: "q"}, t.TempDir(), context.Background())
	select {
	case <-w.Watching():
	default:
		t.Fatal("not watching once another checkout is")
	}
}
