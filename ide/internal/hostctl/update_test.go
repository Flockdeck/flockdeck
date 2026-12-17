package hostctl

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/daily"
	"github.com/jmwri/flockdeck/ide/internal/update"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestOnlyThisComputerQuitsTheHost(t *testing.T) {
	local := false
	quit := make(chan struct{})
	var recorded []string
	u := Updates{
		Updater:  update.New(update.Options{Dir: t.TempDir(), Current: "dev"}),
		Sessions: func() (int, int) { return 3, 1 },
		Local:    func(context.Context) bool { return local },
		Record:   func(_ context.Context, action, _ string) { recorded = append(recorded, action) },
		Quit:     func() { close(quit) },
	}
	h := u.handlers("dev")
	call := func(method, params string) (any, error) {
		return h[method](context.Background(), nil, json.RawMessage(params))
	}

	var coded *proto.Error
	if _, err := call("host.quit", `{}`); !errors.As(err, &coded) || coded.Code != proto.CodeForbidden || len(recorded) != 0 {
		t.Fatal("a device quit the host", err)
	}
	got, err := call("host.updateStatus", `{}`)
	if s, _ := got.(proto.UpdateStatus); err != nil || s.Local || s.Open != 3 || s.Working != 1 || s.Versions == nil {
		t.Fatal(got, err)
	}
	// A build that is no release installs nothing.
	if _, err := call("host.install", `{"version":"v9.0.0"}`); err == nil {
		t.Fatal("installed over a development build")
	}

	local = true
	if _, err := call("host.quit", `{}`); err != nil {
		t.Fatal(err)
	}
	select {
	case <-quit:
	case <-time.After(5 * time.Second):
		t.Fatal("did not quit")
	}
	if len(recorded) != 2 || recorded[1] != "quit" {
		t.Error("recorded", recorded)
	}
}

// With updates off in the environment the daily check never starts. A build of
// a release would otherwise wait here for its first one.
func TestDailyHonoursTheOffSwitch(t *testing.T) {
	t.Setenv("FLOCKDECK_UPDATE", "Off")
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		defer close(done)
		Daily(ctx, update.New(update.Options{Current: "v1.0.0"}), func() bool { return true }, nil)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("the daily check is running")
	}
}

type fakeLatest struct {
	mu     sync.Mutex
	checks int
	fail   bool
}

func (f *fakeLatest) CheckLatest(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	if f.fail {
		return errors.New("the release list could not be reached")
	}
	return nil
}

func (f *fakeLatest) State() update.State {
	return update.State{Latest: "v1.2.0", Available: true}
}

func (f *fakeLatest) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checks
}

// A check that fails is made again at the next look, not a day later, and the
// day between checks is read from the wall clock.
func TestDailyRetriesAndCountsTheDayByTheClock(t *testing.T) {
	f := &fakeLatest{fail: true}
	var mu sync.Mutex
	clock := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	advance := func(d time.Duration) { mu.Lock(); clock = clock.Add(d); mu.Unlock() }
	told := make(chan string, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go checkDaily(ctx, f, func() bool { return true }, func(v string) { told <- v }, now, time.Millisecond, time.Millisecond)

	waitFor := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for", what)
			}
			time.Sleep(time.Millisecond)
		}
	}
	waitFor("retries after a failed check", func() bool { return f.count() >= 3 })
	f.mu.Lock()
	f.fail = false
	f.mu.Unlock()
	select {
	case v := <-told:
		if v != "v1.2.0" {
			t.Fatal(v)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a check that worked told nothing")
	}
	n := f.count()
	time.Sleep(20 * time.Millisecond)
	if f.count() != n {
		t.Fatalf("checked again within the day: %d then %d", n, f.count())
	}
	advance(daily.Day)
	waitFor("the check a day later", func() bool { return f.count() > n })
}
