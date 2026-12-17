package tunnel

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// pausing is a Host with only what pause and Retry use. Each wait is sent to
// waits and ends when released or cut short.
func pausing() (h *Host, waits chan time.Duration, release chan struct{}, now *time.Time) {
	waits, release = make(chan time.Duration, 4), make(chan struct{})
	t := time.Unix(1000, 0)
	h = &Host{retry: make(chan struct{}, 1), now: func() time.Time { return t }}
	h.wait = func(ctx context.Context, d time.Duration) bool {
		waits <- d
		select {
		case <-release:
			return true
		case <-ctx.Done():
			return false
		}
	}
	return h, waits, release, &t
}

func paused(h *Host, d, floor time.Duration) chan struct{} {
	done := make(chan struct{})
	go func() { h.pause(context.Background(), d, floor); close(done) }()
	return done
}

func ended(t *testing.T, done chan struct{}, want bool) {
	t.Helper()
	select {
	case <-done:
		if !want {
			t.Fatal("the wait was cut short")
		}
	case <-time.After(100 * time.Millisecond):
		if want {
			t.Fatal("still waiting")
		}
	}
}

func TestRetrySentDuringADialIsDropped(t *testing.T) {
	h, waits, release, _ := pausing()
	h.Retry() // no wait to end: a dial is in flight
	done := paused(h, time.Minute, 0)
	<-waits
	ended(t, done, false)
	release <- struct{}{}
	ended(t, done, true)
}

func TestRetryIsRateLimited(t *testing.T) {
	h, waits, release, now := pausing()
	done := paused(h, time.Minute, 0)
	<-waits
	h.Retry()
	ended(t, done, true)

	done = paused(h, time.Minute, 0)
	<-waits
	*now = now.Add(retryEvery - time.Second)
	h.Retry()
	ended(t, done, false)
	*now = now.Add(time.Second)
	h.Retry()
	ended(t, done, true)
	close(release)
}

func TestRetryHonoursRetryAfter(t *testing.T) {
	h, waits, release, _ := pausing()
	done := paused(h, time.Minute, 20*time.Second)
	if d := <-waits; d != 20*time.Second {
		t.Fatal(d)
	}
	h.Retry()
	ended(t, done, false)
	release <- struct{}{}
	if d := <-waits; d != 40*time.Second {
		t.Fatal(d)
	}
	ended(t, done, false)
	h.Retry()
	ended(t, done, true)
}

func TestTurningOffAndOnAfterARefusalRegistersAgain(t *testing.T) {
	f := newFixture(t, nil)
	cfg := f.cfg
	cfg.StateDir = t.TempDir()
	cfg.RelayURL, cfg.Credential = "", ""
	f.relay.refuse = http.StatusUnauthorized
	r := NewRemote(cfg, "build-01")
	t.Cleanup(r.Close)
	ctx := context.Background()
	if _, err := r.Enable(ctx, EnableOptions{Relay: f.relay.srv.URL}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the refusal", func() bool { return r.Status().Refused })
	if err := r.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Enable(ctx, EnableOptions{}); err != nil {
		t.Fatal(err)
	}
	f.relay.mu.Lock()
	defer f.relay.mu.Unlock()
	if f.relay.registered != 2 {
		t.Fatal(f.relay.registered, "registrations")
	}
}

// Settings shows this text as it is.
func TestAnUnreachableRelayIsSaidPlainly(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	base, _ := url.Parse(gone.URL + "/")
	h := &Host{base: base, client: noRedirect, cfg: Config{Log: log.New(io.Discard, "", 0)}}
	if _, _, err := h.control(context.Background()); err == nil || err.Error() != "the relay could not be reached" {
		t.Fatal(err)
	}
}

// A relay that refuses the machine's routes leaves no device able to reach
// it, though the control connection is up: that is not shown as connected,
// and the reason is. Once it takes them, it is connected again.
func TestRefusedRoutesAreNotShownAsConnected(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	eventually(t, "connected", func() bool { c, _ := f.host.Status(); return c })
	f.relay.mu.Lock()
	f.relay.noRoutes = http.StatusServiceUnavailable
	f.relay.mu.Unlock()
	f.host.RoutesChanged()
	eventually(t, "not connected, with why", func() bool {
		c, err := f.host.Status()
		return !c && err != nil && strings.Contains(err.Error(), "no device can reach it")
	})
	f.relay.mu.Lock()
	f.relay.noRoutes = 0
	f.relay.mu.Unlock()
	f.host.RoutesChanged() // or the retry after its backoff
	eventually(t, "connected again", func() bool { c, err := f.host.Status(); return c && err == nil })
}
