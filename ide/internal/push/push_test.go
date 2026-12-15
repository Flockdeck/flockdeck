package push

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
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
	mu     sync.Mutex
	subs   map[string]trust.PushSub
	owners []string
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

func (f *fakeDevices) IsOwner(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.owners, id)
}

const endpoint = "https://fcm.googleapis.com/fcm/send/abc"

func service(kinds proto.PushKinds) (*Service, *fakeRelay, *fakeDevices, *time.Time) {
	devices := &fakeDevices{subs: map[string]trust.PushSub{"phone": {Endpoint: endpoint, Kinds: kinds}}}
	relay := &fakeRelay{}
	s := New(devices, nil)
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	// A notification held for its minute goes at once: the tests say when.
	s.sleep = func(context.Context, time.Duration) bool { return true }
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

// A subscription stored before the allowlist, or put in the trust file by
// hand, is not forwarded to the relay.
func TestStoredBadEndpointIsNotForwarded(t *testing.T) {
	s, relay, devices, _ := service(proto.PushKinds{Waiting: true})
	devices.subs["phone"] = trust.PushSub{Endpoint: "https://push.example.com.evil.test/abc", Kinds: proto.PushKinds{Waiting: true}}
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 0 {
		t.Fatalf("sent %v", relay.got)
	}
}

func TestEndpoints(t *testing.T) {
	for e, want := range map[string]bool{
		"http://push.example/a": false, "https://u@push.example/a": false, "https://push.example/a b": false, "": false,
		// The services browsers subscribe with, each with a real-looking shape.
		"https://fcm.googleapis.com/fcm/send/abc":                true,
		"https://android.googleapis.com/gcm/send/abc":            true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc": true,
		"https://push.services.mozilla.com/wpush/v2/abc":         true,
		"https://web.push.apple.com/abc":                         true,
		"https://push.apple.com/abc":                             true,
		"https://wns2-par02p.notify.windows.com/w/?token=abc":    true,
		"https://FCM.googleapis.com/fcm/send/abc":                true,
		"https://fcm.googleapis.com:443/fcm/send/abc":            true,
		// Lookalikes and tricks.
		"https://push.example/abc":                                      false,
		"https://fcm.googleapis.com.evil.test/abc":                      false,
		"https://push.example.com.evil.test/abc":                        false,
		"https://evilfcm.googleapis.com/abc":                            false,
		"https://xnotify.windows.com/abc":                               false,
		"https://evil.test/fcm.googleapis.com":                          false,
		"https://evil.test/?u=https://fcm.googleapis.com/":              false,
		"https://evil.test#@fcm.googleapis.com/":                        false,
		"https://fcm.googleapis.com@evil.test/abc":                      false,
		"https://fcm.googleapis.com:pw@evil.test/abc":                   false,
		"https://evil.test@fcm.googleapis.com/abc":                      false,
		"http://fcm.googleapis.com/abc":                                 false,
		"https://fcm.googleapis.com:8443/abc":                           false,
		"https://fcm.googleapis.com:80/abc":                             false,
		"https://fcm.googleapis.com:/abc":                               false,
		"https://127.0.0.1/abc":                                         false,
		"https://[::1]/abc":                                             false,
		"https://[::ffff:142.250.0.1]/abc":                              false,
		"https://142.250.0.1/abc":                                       false,
		"https://2130706433/abc":                                        false,
		"https://fcm.googleapis.com./abc":                               false,
		"https://fcm.googleapis.com\\@evil.test/abc":                    false,
		"https:fcm.googleapis.com/abc":                                  false,
		"https:///fcm.googleapis.com/abc":                               false,
		"HTTPS://fcm.googleapis.com/abc":                                true,
		"https://" + strings.Repeat("a", 1100) + ".fcm.googleapis.com/": false,
	} {
		if validEndpoint(e) != want {
			t.Errorf("%q: want %v", e, want)
		}
	}
}

// Every push counts against the account's limit at the relay.
func TestWatchTestsShareOneAMinute(t *testing.T) {
	s, relay, devices, now := service(proto.PushKinds{Waiting: true})
	devices.subs["tablet"] = trust.PushSub{Endpoint: endpoint}
	srv := api.New(api.Options{})
	Register(srv, s)
	watch := connectAs(t, srv, trust.Local(context.Background()), proto.RoleWatch)
	test := func(device string) *proto.Error { return watch("push.test", proto.IDParams{ID: device}) }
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

func TestEndingASessionYourselfIsNotAFailure(t *testing.T) {
	s, relay, _, _ := service(proto.PushKinds{Error: true})
	s.Observe("session.exited", proto.SessionExited{ID: "1", ExitCode: -1, Ended: true})
	s.Wait()
	if relay.count() != 0 {
		t.Fatal("pushed a failure for a session its user ended")
	}
}

// A second wait within the minute is held until the minute is up, not lost;
// one that ended in the meantime is not said. Finished and waiting each have
// their own minute.
func TestHeldNotDropped(t *testing.T) {
	relay := &flakyRelay{}
	s, _, advance := retrying(t, relay)
	s.devices.(*fakeDevices).subs["phone"] = trust.PushSub{Endpoint: endpoint, Kinds: proto.PushKinds{Waiting: true, Finished: true}}
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	s.Observe("session.changed", proto.Session{ID: "2", State: proto.StateFinished})
	s.Wait()
	if relay.count() != 2 {
		t.Fatalf("a finished turn after a wait: sent %d, want 2", relay.count())
	}
	advance(30 * time.Second)
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWorking})
	s.Observe("session.changed", proto.Session{ID: "2", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 3 {
		t.Fatalf("a second wait within the minute: sent %d, want it held and sent", relay.count())
	}
	// Answered while it was held.
	s.Observe("session.changed", proto.Session{ID: "2", State: proto.StateWorking})
	held := make(chan struct{})
	s.sleep = func(_ context.Context, d time.Duration) bool {
		s.Observe("session.changed", proto.Session{ID: "3", State: proto.StateWorking})
		close(held)
		return true
	}
	s.Observe("session.changed", proto.Session{ID: "3", State: proto.StateWaiting})
	<-held
	s.Wait()
	if relay.count() != 3 {
		t.Fatalf("a wait that ended while held was sent")
	}
}

// Nobody is told of a session someone has on screen, and a window that
// closes no longer counts.
func TestShownSessionIsNotPushed(t *testing.T) {
	s, relay, _, _ := service(proto.PushKinds{Waiting: true})
	srv := api.New(api.Options{})
	Register(srv, s)
	ctx, cancel := context.WithCancel(trust.Local(context.Background()))
	look := connectAs(t, srv, ctx, proto.RoleOwner)
	if e := look("push.showing", proto.PushShowingParams{Sessions: []string{"1"}}); e != nil {
		t.Fatal(e)
	}
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 0 {
		t.Fatal("a session on screen was pushed")
	}
	cancel()
	for i := 0; i < 100 && func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.showing) > 0 }(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWorking})
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 1 {
		t.Fatalf("after the window closed: sent %d, want 1", relay.count())
	}
}

// What a session does while it is on an Owner's screen is seen there: no
// kind of push goes for it, not only a wait.
func TestAShownSessionIsPushedForNothing(t *testing.T) {
	off := true
	s, relay, _, _ := service(proto.PushKinds{Waiting: true, Finished: true, Error: true, Helpers: &off, Limited: &off})
	s.show(nil, viewer{everyone: true, sessions: []string{"a", "fix"}})
	code := 1
	for _, e := range []proto.Session{
		{ID: "a", State: proto.StateWorking}, {ID: "a", State: proto.StateFinished},
		{ID: "a", State: proto.StateWorking}, {ID: "a", State: proto.StateLimited},
		{ID: "fix", ParentID: "a", State: proto.StateWorking}, {ID: "fix", ParentID: "a", State: proto.StateFinished},
	} {
		s.Observe("session.changed", e)
	}
	s.Observe("session.exited", proto.SessionExited{ID: "a", ExitCode: code})
	s.Wait()
	if relay.count() != 0 {
		t.Fatalf("a session on screen was pushed %d times", relay.count())
	}
}

// A Watch device's screen stands only for that device: the session it shows
// still reaches every other device, and one window counts a bounded list.
func TestAWatchScreenKeepsOnlyItsOwnPush(t *testing.T) {
	s, relay, devices, _ := service(proto.PushKinds{Waiting: true})
	other := "https://fcm.googleapis.com/fcm/send/tablet"
	devices.subs["tablet"] = trust.PushSub{Endpoint: other, Kinds: proto.PushKinds{Waiting: true}}
	many := make([]string, maxShowing+10)
	for i := range many {
		many[i] = "x"
	}
	s.show(nil, viewer{device: "tablet", sessions: append([]string{"1"}, many...)})
	s.mu.Lock()
	kept := len(s.showing[nil].sessions)
	s.mu.Unlock()
	if kept != maxShowing {
		t.Errorf("a window counts %d sessions, want %d", kept, maxShowing)
	}
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	relay.mu.Lock()
	got := slices.Clone(relay.got)
	relay.mu.Unlock()
	if !slices.Equal(got, []string{endpoint}) {
		t.Errorf("pushed to %v, want only the phone", got)
	}
}

// A helper finishing is its work done: pushed to a device that wants
// helpers, though it does not want finished turns, which another session's
// finished turn is. A subscription from before there was a helpers kind
// has none stored, and wants them, as the desktop app does by default.
func TestAFinishedHelperIsPushed(t *testing.T) {
	var old proto.PushKinds
	if err := json.Unmarshal([]byte(`{"waiting":true,"finished":false,"error":true}`), &old); err != nil {
		t.Fatal(err)
	}
	s, relay, _, _ := service(old)
	s.Observe("session.changed", proto.Session{ID: "lead", State: proto.StateWorking})
	s.Observe("session.changed", proto.Session{ID: "lead", State: proto.StateFinished})
	s.Wait()
	if relay.count() != 0 {
		t.Fatalf("a finished turn was pushed: %d", relay.count())
	}
	s.Observe("session.changed", proto.Session{ID: "fix", ParentID: "lead", State: proto.StateWorking})
	s.Observe("session.changed", proto.Session{ID: "fix", ParentID: "lead", State: proto.StateFinished})
	s.Wait()
	if relay.count() != 1 {
		t.Fatalf("a finished helper: sent %d, want 1", relay.count())
	}
}

// Helper done turned off is stored as false and kept, and a device's
// switches show every kind, an old subscription's helpers as on.
func TestHelperDoneOffIsKept(t *testing.T) {
	off := false
	s, relay, devices, _ := service(proto.PushKinds{Waiting: true, Helpers: &off})
	s.Observe("session.changed", proto.Session{ID: "fix", ParentID: "lead", State: proto.StateWorking})
	s.Observe("session.changed", proto.Session{ID: "fix", ParentID: "lead", State: proto.StateFinished})
	s.Wait()
	if relay.count() != 0 {
		t.Fatalf("pushed with Helper done off: %d", relay.count())
	}
	b, err := json.Marshal(devices.subs["phone"].Kinds)
	if err != nil || !strings.Contains(string(b), `"helpers":false`) {
		t.Fatalf("stored %s %v", b, err)
	}
	if k := (proto.PushKinds{Waiting: true}).Said(); k.Helpers == nil || !*k.Helpers {
		t.Fatalf("an old subscription shows %+v", k)
	}
}

// A session that runs out is pushed to a device that subscribed before the
// kind existed, and not to one that turned it off; a turn that merely
// finishes is not pushed as one.
func TestASessionThatRanOutIsPushed(t *testing.T) {
	s, relay, _, now := service(proto.PushKinds{Waiting: true})
	s.Observe("session.changed", proto.Session{ID: "a", State: proto.StateWorking})
	s.Observe("session.changed", proto.Session{ID: "a", State: proto.StateLimited, Limit: &proto.SessionLimit{Reason: proto.LimitRate}})
	s.Wait()
	if relay.count() != 1 {
		t.Fatalf("a session that ran out: sent %d, want 1", relay.count())
	}

	off := false
	s, relay, _, now = service(proto.PushKinds{Waiting: true, Limited: &off})
	*now = now.Add(time.Hour)
	s.Observe("session.changed", proto.Session{ID: "a", State: proto.StateWorking})
	s.Observe("session.changed", proto.Session{ID: "a", State: proto.StateLimited})
	s.Wait()
	if relay.count() != 0 {
		t.Fatalf("pushed with the kind off: %d", relay.count())
	}
	if k := (proto.PushKinds{}).Said(); k.Limited == nil || !*k.Limited {
		t.Fatalf("an old subscription shows %+v", k)
	}
}

// A device added by email is pushed to every Owner device, whatever its
// switches say, and to no Watch device.
func TestADeviceAddedByEmailIsPushedToTheOwners(t *testing.T) {
	s, relay, devices, _ := service(proto.PushKinds{Waiting: true, Finished: true, Error: true})
	const ownerEndpoint = "https://fcm.googleapis.com/fcm/send/owner"
	devices.subs["laptop"] = trust.PushSub{Endpoint: ownerEndpoint}
	devices.owners = []string{"laptop"}
	s.EmailPaired()
	s.Wait()
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if !slices.Equal(relay.got, []string{ownerEndpoint}) {
		t.Errorf("pushed to %v, want only the Owner's endpoint", relay.got)
	}
}

// A device that is gone takes what was sent to it, and when a test was, with
// it: the next notification forgets them.
func TestARemovedDeviceIsForgotten(t *testing.T) {
	s, _, devices, _ := service(proto.PushKinds{Waiting: true, Finished: true})
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	s.mu.Lock()
	s.tested["phone"] = s.now()
	s.mu.Unlock()
	if err := devices.SetPush("phone", nil); err != nil {
		t.Fatal(err)
	}
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateFinished})
	s.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sent) != 0 || len(s.tested) != 0 {
		t.Fatalf("still kept for a removed device: sent %v, tested %v", s.sent, s.tested)
	}
}

// A session marked as maybe stuck is pushed as one that waits, once, when the
// mark has stood ten minutes; not when it is first marked, and not again
// while it stays marked. A device that does not ask about waiting is not told.
func TestASessionStuckTenMinutesIsPushed(t *testing.T) {
	s, relay, _, now := service(proto.PushKinds{Waiting: true})
	working := proto.Session{ID: "a", State: proto.StateWorking}
	s.Observe("session.changed", working)
	marked := working
	marked.StuckSince = "2026-12-05T09:00:00Z"
	s.Observe("session.changed", marked)
	s.Wait()
	if relay.count() != 0 {
		t.Fatalf("pushed when first marked: %d", relay.count())
	}
	long := marked
	long.StuckLong = true
	s.Observe("session.changed", long)
	s.Wait()
	*now = now.Add(2 * between)
	s.Observe("session.changed", long)
	s.Wait()
	if relay.count() != 1 {
		t.Fatalf("sent %d, want 1", relay.count())
	}
	// Unmarked and marked long again, it is told again.
	s.Observe("session.changed", working)
	s.Observe("session.changed", long)
	s.Wait()
	if relay.count() != 2 {
		t.Fatalf("after a second long mark, sent %d, want 2", relay.count())
	}

	s, relay, _, _ = service(proto.PushKinds{Finished: true})
	s.Observe("session.changed", working)
	s.Observe("session.changed", long)
	s.Wait()
	if relay.count() != 0 {
		t.Fatalf("told a device that does not ask about waiting: %d", relay.count())
	}
}

// While someone is at an Owner window, a push waits a moment for an answer
// there, and is not sent once the session has been dealt with. A failure is
// not held, and an unfocused window holds nothing.
func TestAPushWaitsWhileSomeoneIsAtTheDesk(t *testing.T) {
	s, relay, _, _ := service(proto.PushKinds{Waiting: true, Finished: true, Error: true})
	var held []time.Duration
	answer := func() {}
	s.sleep = func(_ context.Context, d time.Duration) bool {
		held = append(held, d)
		answer()
		return true
	}
	s.show(nil, viewer{everyone: true, focused: true})
	answer = func() { s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWorking}) }
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 0 || !slices.Equal(held, []time.Duration{atDesk}) {
		t.Fatalf("a wait answered at the desk: sent %d, held %v", relay.count(), held)
	}
	answer = func() {}
	s.Observe("session.changed", proto.Session{ID: "2", State: proto.StateWorking})
	s.Observe("session.changed", proto.Session{ID: "2", State: proto.StateFinished})
	s.Wait()
	if relay.count() != 1 {
		t.Fatalf("a finished turn left alone at the desk: sent %d, want 1", relay.count())
	}
	held = nil
	s.Observe("session.exited", proto.SessionExited{ID: "3", ExitCode: 2})
	s.Wait()
	if relay.count() != 2 || len(held) != 0 {
		t.Fatalf("a failure: sent %d, held %v", relay.count(), held)
	}
	s.show(nil, viewer{everyone: true})
	s.Observe("session.changed", proto.Session{ID: "4", State: proto.StateWaiting})
	s.Wait()
	if relay.count() != 3 || len(held) != 0 {
		t.Fatalf("no window with the focus: sent %d, held %v", relay.count(), held)
	}
}

// TestAHelperIsPushedOnlyWhenItStaysDone covers five helpers for an hour:
// each of their turns ended in a push, though their lead sent the next at
// once, and the phone was told of work nobody had to look at.
func TestAHelperIsPushedOnlyWhenItStaysDone(t *testing.T) {
	s, relay, _, _ := service(proto.PushKinds{Waiting: true, Error: true})
	var held []time.Duration
	during := func() {}
	s.sleep = func(_ context.Context, d time.Duration) bool {
		held = append(held, d)
		during()
		return true
	}
	s.Observe("session.changed", proto.Session{ID: "lead", State: proto.StateFinished})
	s.Observe("session.changed", proto.Session{ID: "fix", ParentID: "lead", State: proto.StateWorking})
	// Its lead sends the next while the push is held.
	during = func() {
		s.Observe("session.changed", proto.Session{ID: "fix", ParentID: "lead", State: proto.StateWorking})
	}
	s.Observe("session.changed", proto.Session{ID: "fix", ParentID: "lead", State: proto.StateFinished})
	s.Wait()
	if relay.count() != 0 || !slices.Equal(held, []time.Duration{helperSettle}) {
		t.Fatalf("a helper its lead went on with: sent %d, held %v; the lead at rest is no reason", relay.count(), held)
	}
	during = func() {}
	s.Observe("session.changed", proto.Session{ID: "fix", ParentID: "lead", State: proto.StateFinished})
	s.Wait()
	if relay.count() != 1 {
		t.Fatalf("a helper still done: sent %d, want 1", relay.count())
	}
}

// TestAnHourOfFiveHelpersPushesWhatNeedsThePerson plays the hour the
// window's noise test plays: five helpers, six turns each, two waits each,
// the lead going on at once after each of the first five turns. Away from
// the desk, the phone is told of each wait and each helper's work done.
func TestAnHourOfFiveHelpersPushesWhatNeedsThePerson(t *testing.T) {
	s, relay, _, now := service(proto.PushKinds{Waiting: true, Error: true})
	var goOn []string
	s.sleep = func(context.Context, time.Duration) bool {
		for _, id := range goOn {
			s.Observe("session.changed", proto.Session{ID: id, ParentID: "lead", State: proto.StateWorking})
		}
		goOn = nil
		return true
	}
	start := *now
	type step struct {
		at    time.Duration
		id    string
		state proto.SessionState
		next  bool
	}
	var steps []step
	for h := 0; h < 5; h++ {
		id := fmt.Sprintf("helper-%d", h+1)
		for k := 0; k < 6; k++ {
			t0 := time.Duration(h*2+k*10) * time.Minute
			steps = append(steps, step{t0, id, proto.StateWorking, false})
			if k == 1 || k == 4 {
				steps = append(steps, step{t0 + 3*time.Minute, id, proto.StateWaiting, false}, step{t0 + 3*time.Minute + 40*time.Second, id, proto.StateWorking, false})
			}
			steps = append(steps, step{t0 + 9*time.Minute, id, proto.StateFinished, k < 5})
		}
	}
	slices.SortStableFunc(steps, func(a, b step) int { return int(a.at - b.at) })
	for _, st := range steps {
		*now = start.Add(st.at)
		if st.next {
			goOn = append(goOn, st.id)
		}
		s.Observe("session.changed", proto.Session{ID: st.id, ParentID: "lead", State: st.state})
		s.Wait()
	}
	t.Logf("pushes in the hour: %d", relay.count())
	if relay.count() != 15 {
		t.Errorf("pushes = %d, want 15: 10 waits and 5 helpers done", relay.count())
	}
}

// TestAFinishedPushGoesOnlyForTheSessionItWasFor covers a push held while
// someone was at the desk: it went if any session was at rest by then, so a
// turn answered at the desk was pushed for another session idle for hours.
func TestAFinishedPushGoesOnlyForTheSessionItWasFor(t *testing.T) {
	s, relay, _, _ := service(proto.PushKinds{Waiting: true, Finished: true, Error: true})
	during := func() {}
	s.sleep = func(context.Context, time.Duration) bool { during(); return true }
	s.show(nil, viewer{everyone: true, focused: true})
	s.Observe("session.changed", proto.Session{ID: "old", State: proto.StateFinished})
	s.Wait()
	sent := relay.count()
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWorking})
	during = func() { s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateWorking}) }
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateFinished})
	s.Wait()
	if relay.count() != sent {
		t.Fatalf("a turn gone on with at the desk was pushed for another session at rest: sent %d, want %d", relay.count(), sent)
	}
	during = func() {}
	s.Observe("session.changed", proto.Session{ID: "1", State: proto.StateFinished})
	s.Wait()
	if relay.count() != sent+1 {
		t.Fatalf("a turn still ended: sent %d, want %d", relay.count(), sent+1)
	}
}
