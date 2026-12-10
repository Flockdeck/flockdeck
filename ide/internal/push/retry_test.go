package push

import (
	"bytes"
	"context"
	"errors"
	"log"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/tunnel"
	"github.com/jmwri/flockdeck/ide/proto"
)

type later struct{ error }

func (later) Temporary() bool { return true }

// flakyRelay fails the first fails pushes with err.
type flakyRelay struct {
	mu    sync.Mutex
	fails int
	err   error
	tries int
}

func (f *flakyRelay) PushKey(context.Context) (string, error) { return "key", nil }

func (f *flakyRelay) Push(context.Context, string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tries++
	if f.tries <= f.fails {
		return false, f.err
	}
	return false, nil
}

func (f *flakyRelay) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tries
}

// retrying is a service whose waits take no time and move its clock on.
func retrying(t *testing.T, relay Relay) (*Service, *bytes.Buffer, func(time.Duration)) {
	t.Helper()
	s, _, _, _ := service(proto.PushKinds{Waiting: true})
	var logged bytes.Buffer
	s.log = log.New(&logged, "", 0)
	var mu sync.Mutex
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	s.sleep = func(_ context.Context, d time.Duration) bool { advance(d); return true }
	s.SetRelay(relay)
	t.Cleanup(s.Close)
	return s, &logged, advance
}

// A push the relay could not take is sent again, and counts as sent only
// once it went: until then, and for a minute after, nothing more is sent.
func TestPushIsRetriedUntilItGoes(t *testing.T) {
	relay := &flakyRelay{fails: 2, err: later{errors.New("the relay could not be reached")}}
	s, logged, advance := retrying(t, relay)
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 3 || logged.Len() != 0 {
		t.Fatalf("tried %d times, logged %q", relay.count(), logged)
	}
	s.Observe("session.changed", proto.Session{ID: "2", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 3 {
		t.Fatal("sent again within the minute")
	}
	advance(between)
	s.Observe("session.changed", proto.Session{ID: "3", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 4 {
		t.Fatalf("tried %d times", relay.count())
	}
}

// One that keeps failing is dropped after a few minutes and logged once; a
// device that failed was not marked as told, so the next one goes.
func TestPushIsDroppedAfterAWhile(t *testing.T) {
	relay := &flakyRelay{fails: 1000, err: later{errors.New("the relay could not be reached")}}
	s, logged, _ := retrying(t, relay)
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if n := relay.count(); n < 3 || n > 10 {
		t.Fatalf("tried %d times", n)
	}
	if bytes.Count(logged.Bytes(), []byte("push:")) != 1 {
		t.Fatalf("logged %q", logged)
	}
	relay.mu.Lock()
	relay.fails = 0
	relay.mu.Unlock()
	before := relay.count()
	s.Observe("session.changed", proto.Session{ID: "2", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != before+1 {
		t.Fatal("a device whose push failed was treated as told")
	}
}

// A refusal that will not change is not retried, and remote access being off
// is not an error at all.
func TestPushRefusalsAndRemoteOff(t *testing.T) {
	relay := &flakyRelay{fails: 1000, err: errors.New("push notifications are not part of this account's plan")}
	s, logged, _ := retrying(t, relay)
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 1 || logged.Len() == 0 {
		t.Fatalf("tried %d, logged %q", relay.count(), logged)
	}
	off := &flakyRelay{fails: 1000, err: tunnel.ErrDisabled}
	s, logged, _ = retrying(t, off)
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if off.count() != 1 || logged.Len() != 0 {
		t.Fatalf("tried %d, logged %q", off.count(), logged)
	}
}

// Close ends a retry that is waiting.
func TestCloseEndsRetries(t *testing.T) {
	relay := &flakyRelay{fails: 1000, err: later{errors.New("the relay could not be reached")}}
	s, _, _ := retrying(t, relay)
	s.sleep = sleep
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited on the retries")
	}
}

// offRelay fails each push it is given, and turns the device's waiting
// notifications off as the first one fails.
type offRelay struct {
	flakyRelay
	devices *fakeDevices
}

func (o *offRelay) Push(ctx context.Context, e string) (bool, error) {
	if o.count() == 0 {
		o.devices.mu.Lock()
		sub := o.devices.subs["phone"]
		sub.Kinds.Waiting = false
		o.devices.subs["phone"] = sub
		o.devices.mu.Unlock()
	}
	return o.flakyRelay.Push(ctx, e)
}

// A retry that waited out the relay went even after the device had turned
// that kind of notification off.
func TestARetryStopsOnceTheDeviceNoLongerWantsIt(t *testing.T) {
	relay := &offRelay{flakyRelay: flakyRelay{fails: 5, err: later{errors.New("the relay could not be reached")}}}
	s, _, _ := retrying(t, relay)
	relay.devices = s.devices.(*fakeDevices)
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 1 {
		t.Errorf("tried %d times after waiting was turned off", relay.count())
	}
}
