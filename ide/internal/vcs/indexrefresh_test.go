package vcs

import (
	"context"
	"sync"
	"testing"
	"time"
)

// A slow status refreshes the index only while the checkout is quiet, once,
// and not again within refreshAgain; a fast status never does.
func TestASlowStatusRefreshesAQuietCheckoutOnce(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var ran []string
	r := newIndexRefresh(func(_ context.Context, dir string) error {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, dir)
		return nil
	}, func() time.Time { return now })
	busy := map[string]bool{"work": true}
	r.quiet = func(dir string) bool { return !busy[dir] }
	ctx := context.Background()
	after := func(dir string, took time.Duration) {
		t.Helper()
		// A refresh it starts is waited for; one it does not start, briefly.
		ended := make(chan struct{})
		r.after(ctx, dir, took, func() { close(ended) })
		select {
		case <-ended:
		case <-time.After(100 * time.Millisecond):
		}
	}
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(ran)
	}

	after("work", 2*time.Second)
	if n := count(); n != 0 {
		t.Fatalf("a checkout with a session at work was refreshed %d times", n)
	}
	after("idle", slowStatus/2)
	if n := count(); n != 0 {
		t.Fatal("a fast status refreshed the index")
	}
	after("idle", 2*time.Second)
	after("idle", 2*time.Second)
	now = now.Add(refreshAgain / 2)
	after("idle", 2*time.Second)
	if n := count(); n != 1 {
		t.Fatalf("a quiet checkout was refreshed %d times, want once", n)
	}
	// Once the session is idle, the next slow status refreshes, as nothing
	// was tried while it worked.
	busy["work"] = false
	after("work", 2*time.Second)
	if n := count(); n != 2 || ran[1] != "work" {
		t.Fatalf("refreshed %q, want work after idle", ran)
	}
	now = now.Add(refreshAgain)
	after("idle", 2*time.Second)
	if n := count(); n != 3 {
		t.Fatalf("refreshed %d times, want a second refresh of idle after %v", n, refreshAgain)
	}
}

// Until RefreshIndexWhen is called, nothing is refreshed.
func TestNoRefreshWithoutAQuietCheck(t *testing.T) {
	r := newIndexRefresh(func(context.Context, string) error {
		t.Error("refreshed with no way to tell the checkout is quiet")
		return nil
	}, time.Now)
	r.after(context.Background(), "dir", time.Hour, nil)
	time.Sleep(20 * time.Millisecond)
}
