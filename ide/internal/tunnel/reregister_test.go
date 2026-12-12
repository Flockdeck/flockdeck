package tunnel

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// quickReregistering makes the waits between registrations a millisecond.
func quickReregistering(t *testing.T) {
	t.Helper()
	old := reregisterDelays
	reregisterDelays = []time.Duration{time.Millisecond}
	t.Cleanup(func() { reregisterDelays = old })
}

// connectedRemote is a Remote registered with f's relay and connected, with
// the fixture's identity, so f's paired devices reach it.
func connectedRemote(t *testing.T, f *fixture) *Remote {
	t.Helper()
	cfg := f.cfg
	cfg.RelayURL, cfg.Credential = "", ""
	r := NewRemote(cfg, "build-01")
	t.Cleanup(r.Close)
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: f.relay.srv.URL}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the first connection", func() bool { return r.Status().Connected })
	return r
}

// revoke has the relay drop the host's credential on its live connection, as
// it does when a restore revokes every desktop's token, and refuse it after.
func revoke(f *fixture, change func(*relay)) {
	f.relay.mu.Lock()
	f.relay.refuse = http.StatusUnauthorized
	if change != nil {
		change(f.relay)
	}
	ws := f.relay.control
	f.relay.mu.Unlock()
	go ws.Close(4001, "this desktop is no longer registered with the relay")
}

// A desktop whose working credential the relay refuses registers again by
// itself and reconnects, with the same identity and device list, so a device
// paired before reaches it without pairing again.
func TestARefusedDesktopRegistersAgainByItself(t *testing.T) {
	quickReregistering(t)
	f := newFixture(t, nil)
	phone := f.pair(proto.RoleOwner)
	r := connectedRemote(t, f)
	revoke(f, func(rel *relay) { rel.acceptOnRegister = true })
	eventually(t, "registering again and reconnecting", func() bool {
		f.relay.mu.Lock()
		defer f.relay.mu.Unlock()
		return f.relay.registered == 2 && f.relay.controls == 2 && r.Status().Connected
	})
	if resp := f.client(phone).call("projects.list", nil); resp.Error != nil {
		t.Fatal(resp.Error)
	}
}

// On a relay that wants a verified email, registering again needs the person:
// the desktop starts it once and waits for them, showing the page and the
// match code, and asks the relay nothing more meanwhile.
func TestARefusedDesktopAsksForTheEmailStepOnce(t *testing.T) {
	quickReregistering(t)
	r, rel, _ := verifiedRemote(t, func(rel *relay) { rel.verified = true })
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the first connection", func() bool { return r.Status().Connected })
	rel.mu.Lock()
	rel.verified, rel.refuse = false, http.StatusUnauthorized
	ws := rel.control
	rel.mu.Unlock()
	go ws.Close(4001, "this desktop is no longer registered with the relay")
	eventually(t, "the email step", func() bool {
		st := r.Status()
		return st.Refused && st.Verify != nil && st.Verify.MatchCode == "ABCD-1234"
	})
	time.Sleep(100 * time.Millisecond)
	rel.mu.Lock()
	defer rel.mu.Unlock()
	if rel.starts != 2 || rel.registerCalls != 1 {
		t.Fatalf("started %d registrations and asked to register %d times, want 2 and 1", rel.starts, rel.registerCalls)
	}
}

// A registration the relay refuses is not asked for again by itself, and nor
// is one for a credential refused before it ever connected: either needs the
// person, and asking again would only be refused again.
func TestARefusedRegistrationIsNotRepeated(t *testing.T) {
	quickReregistering(t)
	f := newFixture(t, nil)
	r := connectedRemote(t, f)
	revoke(f, func(rel *relay) { rel.noRegister = "this relay is taking no new accounts" })
	eventually(t, "the attempt", func() bool {
		f.relay.mu.Lock()
		defer f.relay.mu.Unlock()
		return f.relay.registerCalls == 2
	})
	time.Sleep(100 * time.Millisecond)
	f.relay.mu.Lock()
	calls := f.relay.registerCalls
	f.relay.mu.Unlock()
	if calls != 2 || !r.Status().Refused {
		t.Fatalf("asked to register %d times, refused %v; want 2, true", calls, r.Status().Refused)
	}
}

// A relay that revokes each new credential as soon as it connects gets one
// registration by itself, not one after another: the desktop then waits for
// the person, as a refusal did before it registered again by itself.
func TestARelayThatKeepsRevokingGetsOneRegistrationByItself(t *testing.T) {
	quickReregistering(t)
	f := newFixture(t, nil)
	r := connectedRemote(t, f)
	revoke(f, func(rel *relay) {
		rel.acceptOnRegister = true
		rel.revokeOnConnect = true
	})
	eventually(t, "registering again and being refused again", func() bool {
		f.relay.mu.Lock()
		defer f.relay.mu.Unlock()
		return f.relay.registerCalls >= 2 && f.relay.controls >= 2 && r.Status().Refused
	})
	time.Sleep(100 * time.Millisecond)
	f.relay.mu.Lock()
	calls := f.relay.registerCalls
	f.relay.mu.Unlock()
	if calls != 2 || !r.Status().Refused {
		t.Fatalf("asked to register %d times, refused %v; want 2, true", calls, r.Status().Refused)
	}
}

// A refusal an hour or more after the desktop last registered by itself is
// a new revocation, such as another restore, and is registered for again.
func TestARefusalAnHourLaterRegistersAgainByItself(t *testing.T) {
	quickReregistering(t)
	f := newFixture(t, nil)
	r := connectedRemote(t, f)
	var later atomic.Int64
	r.mu.Lock()
	r.now = func() time.Time { return time.Now().Add(time.Duration(later.Load())) }
	r.mu.Unlock()
	for want := 2; want <= 3; want++ {
		revoke(f, func(rel *relay) { rel.acceptOnRegister = true })
		eventually(t, "registering again and reconnecting", func() bool {
			f.relay.mu.Lock()
			defer f.relay.mu.Unlock()
			return f.relay.registered == want && f.relay.controls == want && r.Status().Connected
		})
		later.Add(int64(reregisterQuiet))
	}
}
