package vcs

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Callers who ask while a status runs share one run that starts after it,
// rather than each starting git: the first caller is answered by the first
// run, and the rest by the second.
func TestStatusCallersShareTheNextRun(t *testing.T) {
	s := newStatusShare()
	gate := make(chan struct{})
	var runs atomic.Int32
	run := func(context.Context) (proto.StatusResult, error) {
		n := runs.Add(1)
		if n == 1 {
			<-gate
		}
		return proto.StatusResult{Head: strconv.Itoa(int(n)), Changes: []proto.Change{{Path: "a"}}}, nil
	}
	ctx := context.Background()
	first := make(chan proto.StatusResult, 1)
	go func() {
		res, _ := s.get(ctx, "p0", "dir", run)
		first <- res
	}()
	waitFor(t, func() bool { return runs.Load() == 1 })

	const others = 9
	var wg sync.WaitGroup
	got := make([]proto.StatusResult, others)
	for i := range others {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], _ = s.get(ctx, "p"+strconv.Itoa(i+1), "dir", run)
		}()
	}
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		r := s.runs["dir"]
		return r != nil && r.next != nil && r.next.waiting == others-1
	})
	close(gate)
	wg.Wait()

	if res := <-first; res.Head != "1" || res.Checkout.ProjectID != "p0" {
		t.Fatalf("the first caller got run %s for %q, want run 1 for p0", res.Head, res.Checkout.ProjectID)
	}
	for i, res := range got {
		if res.Head != "2" {
			t.Errorf("caller %d got run %s, want the shared run 2", i+1, res.Head)
		}
		if want := "p" + strconv.Itoa(i+1); res.Checkout.ProjectID != want {
			t.Errorf("caller %d got project %q, want %q", i+1, res.Checkout.ProjectID, want)
		}
	}
	if n := runs.Load(); n != 2 {
		t.Fatalf("git status ran %d times for %d callers, want 2", n, others+1)
	}
	// Each caller has its own list, so one changing it changes no other's.
	got[0].Changes[0].Path = "changed"
	if got[1].Changes[0].Path != "a" {
		t.Fatal("two callers share one list of changes")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.runs) != 0 {
		t.Fatalf("%d runs are still kept after all ended", len(s.runs))
	}
}

// A caller who gives up does not end the run others wait on.
func TestStatusCallerGivingUpLeavesTheRun(t *testing.T) {
	s := newStatusShare()
	gate := make(chan struct{})
	run := func(ctx context.Context) (proto.StatusResult, error) {
		<-gate
		return proto.StatusResult{Head: "x"}, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	quit := make(chan error, 1)
	go func() {
		_, err := s.get(ctx, "", "dir", run)
		quit <- err
	}()
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.runs["dir"] != nil
	})
	s.mu.Lock()
	r := s.runs["dir"]
	s.mu.Unlock()
	cancel()
	if err := <-quit; err == nil {
		t.Fatal("a caller whose context ended got no error")
	}
	close(gate)
	<-r.done
	if r.err != nil || r.res.Head != "x" {
		t.Fatalf("the run ended with %q, %v; want its own answer", r.res.Head, r.err)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}
