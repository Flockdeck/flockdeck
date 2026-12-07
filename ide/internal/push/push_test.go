package push

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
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

// Every push counts against the account's limit at the relay.
func TestWatchTestsShareOneAMinute(t *testing.T) {
	s, relay, devices, now := service(proto.PushKinds{Waiting: true})
	devices.subs["tablet"] = trust.PushSub{Endpoint: endpoint}
	srv := api.New(api.Options{})
	Register(srv, s)
	test := connectWatch(t, srv)
	for range 12 {
		test("phone")
		test("tablet")
		*now = now.Add(betweenTests)
	}
	s.Wait()
	if relay.count() != 1 {
		t.Fatalf("one minute of tests sent %d", relay.count())
	}
	if err := test("tablet"); err != nil {
		t.Fatalf("a minute later: %v", err)
	}
	if relay.count() != 2 {
		t.Fatalf("sent %d", relay.count())
	}
}

type pipe struct{ in, out chan []byte }

func (p pipe) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-p.in:
		return b, nil
	case <-ctx.Done():
		return nil, io.EOF
	}
}

func (p pipe) Write(ctx context.Context, b []byte) error {
	select {
	case p.out <- b:
		return nil
	case <-ctx.Done():
		return io.EOF
	}
}

func (p pipe) Close() error { return nil }

// connectWatch opens a watching connection and returns its push.test.
func connectWatch(t *testing.T, srv *api.Server) func(device string) *proto.Error {
	p := pipe{make(chan []byte), make(chan []byte, 64)}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	go srv.ServeConn(trust.Local(ctx), p, proto.RoleWatch)
	var id uint64
	call := func(method string, params any) *proto.Error {
		id++
		raw, _ := json.Marshal(params)
		req, _ := json.Marshal(proto.Request{ID: id, Method: method, Params: raw})
		b, _ := proto.Frame{Type: proto.FrameControl, Payload: req}.Encode()
		p.in <- b
		for {
			select {
			case b := <-p.out:
				f, err := proto.Decode(b)
				if err != nil {
					t.Fatal(err)
				}
				var res proto.Response
				if f.Type == proto.FrameControl && json.Unmarshal(f.Payload, &res) == nil && res.ID == id {
					return res.Error
				}
			case <-ctx.Done():
				t.Fatal("timed out")
			}
		}
	}
	if err := call("hello", proto.HelloParams{Major: proto.Major}); err != nil {
		t.Fatal(err)
	}
	return func(device string) *proto.Error { return call("push.test", proto.IDParams{ID: device}) }
}

func TestEndingASessionYourselfIsNotAFailure(t *testing.T) {
	s, relay, _, _ := service(proto.PushKinds{Error: true})
	s.Observe("session.exited", proto.SessionExited{ID: "1", ExitCode: -1, Ended: true})
	s.Wait()
	if relay.count() != 0 {
		t.Fatal("pushed a failure for a session its user ended")
	}
}
