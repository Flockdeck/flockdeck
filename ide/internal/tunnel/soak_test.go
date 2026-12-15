package tunnel

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/internal/procstat"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

// TestSoakRelay runs the relay side of a host through many cycles, sampled
// by procstat.Soak, to find what grows over a long uptime.
//
// Each cycle a paired device calls through a tunnel. Then the relay goes away
// cleanly and comes back; the connection is cut as a network drop cuts it,
// with no close; and the relay revokes the credential, so the desktop
// registers again and starts a new host, as it does after a relay restore.
// The fake relay is in this process, so its share is in the counts too.
func TestSoakRelay(t *testing.T) {
	soak := procstat.StartSoak(t)
	quickReregistering(t)
	f := newFixture(t, nil)
	phone := f.pair(proto.RoleOwner)
	r := connectedRemote(t, f)
	// Each revoke is an hour after the last registration, past
	// reregisterQuiet, so the desktop registers again every time.
	var hours atomic.Int64
	r.mu.Lock()
	r.now = func() time.Time { return time.Now().Add(time.Duration(hours.Load()) * time.Hour) }
	r.mu.Unlock()

	for i := range soak.Cycles + 1 {
		soak.Sample(i)
		if i == soak.Cycles {
			break
		}
		// A subtest per cycle, so what the harness keeps for its cleanup goes
		// with the cycle.
		t.Run("cycle", func(t *testing.T) {
			f.t, f.relay.t = t, t
			soakCycle(t, f, r, phone, &hours)
		})
		if t.Failed() {
			return
		}
	}
}

func soakCycle(t *testing.T, f *fixture, r *Remote, phone *secure.Identity, hours *atomic.Int64) {
	t.Helper()
	call := func() {
		t.Helper()
		c := f.client(phone)
		if resp := c.call("projects.list", nil); resp.Error != nil {
			t.Fatal(resp.Error)
		}
		c.c.Close()
	}
	reconnected := func(what string, cut func(*websocket.Conn)) {
		t.Helper()
		f.relay.mu.Lock()
		ws, controls := f.relay.control, f.relay.controls
		f.relay.seen.Reset()
		f.relay.mu.Unlock()
		cut(ws)
		eventually(t, what, func() bool {
			f.relay.mu.Lock()
			defer f.relay.mu.Unlock()
			return f.relay.controls > controls && r.Status().Connected
		})
	}
	// The fake device list keeps each connection it admitted, for revoke, and
	// the fixture each call made: neither is the host's.
	f.list.mu.Lock()
	clear(f.list.live)
	f.list.mu.Unlock()
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
	call()
	reconnected("reconnecting after the relay went away", func(ws *websocket.Conn) { go ws.Close(websocket.StatusGoingAway, "") })
	call()
	reconnected("reconnecting after a cut", func(ws *websocket.Conn) { ws.CloseNow() })
	call()
	f.relay.mu.Lock()
	registered := f.relay.registered
	f.relay.mu.Unlock()
	hours.Add(2)
	reconnected("registering again after a revoke", func(*websocket.Conn) { revoke(f, func(rel *relay) { rel.acceptOnRegister = true }) })
	eventually(t, "the new registration", f.relay.with(func() bool { return f.relay.registered > registered }))
	call()
}
