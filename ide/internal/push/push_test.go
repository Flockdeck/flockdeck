package push

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
)

type fakeRelay struct {
	mu   sync.Mutex
	got  []string
	gone bool
}

func (f *fakeRelay) PushKey(context.Context) (string, error) { return "key", nil }

func (f *fakeRelay) Push(_ context.Context, endpoint string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, endpoint)
	return f.gone, nil
}

func (f *fakeRelay) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got)
}

type fakeDevices struct {
	mu   sync.Mutex
	subs map[string]trust.PushSub
}

func (f *fakeDevices) PushDevices() []trust.PushDevice {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []trust.PushDevice
	for id, s := range f.subs {
		out = append(out, trust.PushDevice{ID: id, Name: id, Sub: s})
	}
	return out
}

func (f *fakeDevices) SetPush(id string, sub *trust.PushSub) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sub == nil {
		delete(f.subs, id)
	} else {
		f.subs[id] = *sub
	}
	return nil
}

func (f *fakeDevices) IsOwner(string) bool { return false }

const endpoint = "https://push.example/abc"

func service(kinds proto.PushKinds) (*Service, *fakeRelay, *fakeDevices, *time.Time) {
	devices := &fakeDevices{subs: map[string]trust.PushSub{"phone": {Endpoint: endpoint, Kinds: kinds}}}
	relay := &fakeRelay{}
	s := New(devices, nil)
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.SetRelay(relay)
	return s, relay, devices, &now
}

// The relay is given the endpoint and nothing else, whatever the session says.
// Relay.Push has no other argument to give it.
func TestOnlyTheEndpointLeaves(t *testing.T) {
	s, relay, _, now := service(proto.PushKinds{Waiting: true, Finished: true, Error: true})
	secret := proto.Session{ID: "1", Name: "secret name", Checkout: "/secret/project", Tool: "Bash rm -rf secret", State: proto.StateWaiting}
	s.Observe("session.changed", secret)
	s.Wait()
	s.Observe("session.changed", secret) // still waiting
	*now = now.Add(2 * time.Minute)
	s.Observe("session.changed", secret)
	secret.State = proto.StateFinished
	s.Observe("session.changed", secret)
	s.Wait()
	*now = now.Add(2 * time.Minute)
	s.Observe("session.exited", proto.SessionExited{ID: "1", ExitCode: 0})
	s.Observe("session.exited", proto.SessionExited{ID: "2", ExitCode: 3})
	s.Wait()
	if len(relay.got) != 3 {
		t.Fatalf("sent %v", relay.got)
	}
	for _, got := range relay.got {
		if got != endpoint {
			t.Fatalf("sent %q", got)
		}
	}
}

func TestKindsAndRate(t *testing.T) {
	s, relay, _, now := service(proto.PushKinds{Waiting: true})
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateFinished})
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Observe("session.changed", proto.Session{ID: "2", State: proto.StateWaiting}) // within the minute
	s.Wait()
	*now = now.Add(between)
	s.Observe("session.changed", proto.Session{ID: "3", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 2 {
		t.Fatalf("sent %d", relay.count())
	}
}

func TestGoneSubscriptionIsDropped(t *testing.T) {
	s, relay, devices, _ := service(proto.PushKinds{Waiting: true})
	relay.gone = true
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if len(devices.PushDevices()) != 0 {
		t.Fatal("kept")
	}
}

func TestEndpoints(t *testing.T) {
	for e, want := range map[string]bool{endpoint: true, "http://push.example/a": false, "https://u@push.example/a": false, "https://push.example/a b": false, "": false} {
		if validEndpoint(e) != want {
			t.Errorf("%q", e)
		}
	}
}
