package gitx

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// withGate puts a gate of places in for the test.
func withGate(t *testing.T, places int) *gated {
	t.Helper()
	old := gate
	gate = newGate(places)
	t.Cleanup(func() { gate = old })
	return gate
}

// Opening a folder of four repositories asked for about 34 git at once.
func TestNoMoreGitRunAtOnceThanTheGateHasPlaces(t *testing.T) {
	g := withGate(t, 3)
	var now, most atomic.Int32
	// Every run holds its place until the gate is seen full, with the rest
	// waiting in line, so the count does not hang on how the runs are timed.
	release := make(chan struct{})
	let := sync.OnceFunc(func() { close(release) })
	defer let()
	withHook(t, func(context.Context, []string) error {
		n := now.Add(1)
		defer now.Add(-1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		<-release
		return nil
	})
	dir := t.TempDir()
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := ReadOnly(context.Background(), dir, "--version"); err != nil {
				t.Error(err)
			}
		}()
	}
	waitFor(t, "3 git running and 9 in line", func() bool {
		front, _ := g.waiting()
		return now.Load() == 3 && front == 9
	})
	let()
	wg.Wait()
	if got := most.Load(); got != 3 {
		t.Errorf("%d git ran at once, want the gate's 3", got)
	}
}

// waitFor polls until ok, or fails the test.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("never:", what)
}

func (g *gated) waiting() (front, back int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.front), len(g.back)
}

func TestAReadForTheScreenGoesBeforeASweepThatWaitedLonger(t *testing.T) {
	t.Parallel()
	g := newGate(1)
	leave, _ := g.enter(context.Background(), false)
	order := make(chan string, 2)
	wait := func(name string, background bool) {
		l, err := g.enter(context.Background(), background)
		if err != nil {
			t.Error(err)
			return
		}
		order <- name
		l()
	}
	go wait("sweep", true)
	waitFor(t, "the sweep in line", func() bool { _, b := g.waiting(); return b == 1 })
	go wait("screen", false)
	waitFor(t, "the read in line", func() bool { f, _ := g.waiting(); return f == 1 })
	leave()
	if first, second := <-order, <-order; first != "screen" || second != "sweep" {
		t.Errorf("went in as %s, then %s", first, second)
	}
}

func TestBackgroundWorkHoldsAtMostHalfThePlaces(t *testing.T) {
	t.Parallel()
	g := newGate(4)
	bg := Background(context.Background())
	for range 2 {
		if _, err := g.enter(bg, true); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(bg, 50*time.Millisecond)
	defer cancel()
	if _, err := g.enter(ctx, true); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a third sweep got in: %v", err)
	}
	if f, b := g.waiting(); f != 0 || b != 0 {
		t.Errorf("one that gave up stayed in line: %d, %d", f, b)
	}
	if _, err := g.enter(context.Background(), false); err != nil {
		t.Fatal("a read for the screen waited behind sweeps:", err)
	}
}

func TestARunThatGivesUpWaitingSaysWhichAndLeavesNoPlaceTaken(t *testing.T) {
	g := withGate(t, 1)
	leave, _ := g.enter(context.Background(), false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := ReadOnly(ctx, t.TempDir(), "rev-parse", "HEAD")
		done <- err
	}()
	waitFor(t, "the run in line", func() bool { f, _ := g.waiting(); return f == 1 })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	leave()
	if g.free != 1 {
		t.Errorf("%d places free after everyone left, want 1", g.free)
	}
}

// A fetch waits on the remote for minutes at a time; holding a place would
// keep the screen's reads waiting with it.
func TestANetworkCommandTakesNoPlace(t *testing.T) {
	g := withGate(t, 1)
	leave, _ := g.enter(context.Background(), false)
	defer leave()
	ran := make(chan struct{}, 1)
	withHook(t, func(_ context.Context, args []string) error {
		if afterConfig(args)[0] == "fetch" {
			ran <- struct{}{}
		}
		return errors.New("no remote here")
	})
	_, _ = ReadOnly(context.Background(), t.TempDir(), "fetch")
	select {
	case <-ran:
	default:
		t.Fatal("the fetch waited for a place")
	}
}
