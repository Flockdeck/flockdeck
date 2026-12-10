package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

const (
	credential = "host-credential"
	pollCode   = "poll-code-1234"
)

func TestAPIOverTheTunnel(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	c := f.client(f.pair(proto.RoleOwner))
	secret := strings.Repeat("plainly-secret ", 20000) // over one relay message
	if resp := c.call("projects.list", map[string]string{"x": secret}); resp.Error != nil {
		t.Fatal(resp.Error)
	}
	f.mu.Lock()
	calls := fmt.Sprint(f.calls)
	f.mu.Unlock()
	if calls != "[projects.list remote=true]" {
		t.Fatal(calls)
	}
	f.relay.mu.Lock()
	defer f.relay.mu.Unlock()
	for _, plain := range []string{"plainly-secret", "projects.list", "hello", "build-01"} {
		if bytes.Contains(f.relay.seen.Bytes(), []byte(plain)) {
			t.Errorf("the relay saw %q", plain)
		}
	}
	if f.relay.largest > maxMessage {
		t.Errorf("a message of %d bytes", f.relay.largest)
	}
}

func TestFrameOutsideTLSIsNotActedOn(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	raw := f.relay.connect(`"routeId":"r1"`)
	body, _ := json.Marshal(proto.Request{ID: 1, Method: "projects.list"})
	msg, _ := proto.Frame{Type: proto.FrameControl, Payload: body}.Encode()
	go raw.Write(msg)
	got, _ := io.ReadAll(raw) // a TLS alert at most, then the end
	if bytes.Contains(got, []byte(`"id"`)) {
		t.Fatalf("answered in clear: %q", got)
	}
	eventually(t, "the refusal", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.refused) == 1 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 0 {
		t.Fatal(f.calls)
	}
}

func TestWhatTheRelaySaysDecidesNothing(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	watcher := f.pair(proto.RoleWatch)

	for _, claim := range []string{`"pair":true`, `"routeId":"another"`, `"routeId":"r1","role":"owner","origin":"https://evil"`} {
		c, role, err := f.dial(f.relay.connect(claim), watcher)
		if err != nil {
			t.Fatalf("%s: %v", claim, err)
		}
		if role != proto.RoleWatch {
			t.Fatalf("%s: role %q", claim, role)
		}
		c.Close()
		if _, _, err := f.dial(f.relay.connect(claim), newIdentity(t)); err == nil {
			t.Fatalf("%s: a stranger was admitted", claim)
		}
	}
	c := f.client(watcher)
	if resp := c.call("projects.close", proto.Empty{}); resp.Error == nil || resp.Error.Code != proto.CodeForbidden {
		t.Fatal("a watch device wrote", resp.Error)
	}
}

func TestRevokeDropsTheLiveConnection(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	id := f.pair(proto.RoleOwner)
	c := f.client(id)
	began := time.Now()
	f.list.revoke(id)
	if took := time.Since(began); took > time.Second {
		t.Fatalf("revoke waited %v on the connection", took)
	}
	if _, err := c.read(); err == nil {
		t.Fatal("still connected")
	}
	if _, _, err := f.dial(f.relay.connect(`"routeId":"r1"`), id); err == nil {
		t.Fatal("connected again")
	}
}

func TestStoppingClosesConnections(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	c := f.client(f.pair(proto.RoleOwner))
	f.cancel()
	if _, err := c.read(); err == nil {
		t.Fatal("still connected")
	}
	if err := <-f.ran; err != nil {
		t.Fatal(err)
	}
}

func TestIdleConnectionIsClosed(t *testing.T) {
	f := newFixture(t, func(c *Config) {
		c.Timing = secure.Timing{Idle: 200 * time.Millisecond, Keepalive: time.Hour}
	})
	f.start()
	id := f.pair(proto.RoleOwner)
	c, _, err := f.dial(f.relay.connect(`"routeId":"r1"`), id) // its keepalive is 30 s
	if err != nil {
		t.Fatal(err)
	}
	go c.Read(context.Background())
	eventually(t, "the idle close", func() bool { return isClosed(c) })
}

// Eight connections may wait for their handshake at once, so of nine exactly
// one is refused. It need not be the last one connected.
func TestWaitingConnectionsAreLimited(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	var conns []net.Conn
	for range 9 {
		conns = append(conns, f.relay.connect(`"routeId":"r1"`)) // and says nothing
	}
	busy := func() (n int) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, r := range f.refused {
			if r == secure.ReasonBusy {
				n++
			}
		}
		return n
	}
	eventually(t, "a busy refusal", func() bool { return busy() > 0 })
	closed := 0
	for _, c := range conns {
		c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		if _, err := c.Read(make([]byte, 1)); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
			closed++
		}
	}
	// Count busy refusals only: the eight can also hit the bind timeout.
	if n := busy(); n != 1 || closed < 1 {
		f.mu.Lock()
		defer f.mu.Unlock()
		t.Fatal("busy", n, "closed", closed, "refused", f.refused)
	}
}

func TestPairingConnectionGoesToPair(t *testing.T) {
	expires := time.Now().Add(time.Minute)
	got := make(chan string, 1)
	f := newFixture(t, func(c *Config) {
		c.Pairing = func() (time.Time, bool) { return expires, true }
		c.Pair = func(_ context.Context, conn *secure.Conn) { got <- conn.ALPN() }
	})
	f.start()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := secure.DialPair(ctx, f.relay.connect(`"routeId":"r1"`), newIdentity(t), f.hostID.Fingerprint(), secure.Timing{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case alpn := <-got:
		if alpn != secure.ALPNPair {
			t.Fatal(alpn)
		}
	case <-ctx.Done():
		t.Fatal("Pair was not called")
	}
}

func TestRendezvousAndRoutes(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	ctx := context.Background()
	if err := f.host.OpenRendezvous(ctx, hashOf("rendezvous"), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if !f.relay.with(func() bool { return f.relay.rendezvous == hashOf("rendezvous") })() {
		t.Fatal("rendezvous", f.relay.rendezvous)
	}
	if f.host.OpenRendezvous(ctx, hashOf("rendezvous"), time.Hour) == nil {
		t.Fatal("a rendezvous of an hour was sent")
	}
	f.mu.Lock()
	f.routes = append(f.routes, Route{ID: "r2", Hash: hashOf("two")})
	f.mu.Unlock()
	f.host.RoutesChanged()
	eventually(t, "the new set", f.relay.with(func() bool { return len(f.relay.routes) == 2 }))
	// A set that is already out of date is corrected.
	if err := f.host.SetRoutes(ctx, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the current set again", f.relay.with(func() bool { return len(f.relay.routes) == 2 }))
	f.cancel()
	<-f.ran
	if err := f.host.RemoveRoutes(ctx); err != nil {
		t.Fatal(err)
	}
	if !f.relay.with(func() bool { return len(f.relay.routes) == 0 && f.relay.rendezvous == "" })() {
		t.Fatal("not removed")
	}
}

func TestReconnectSendsTheFullRouteSet(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	for _, code := range []websocket.StatusCode{websocket.StatusGoingAway, 4002, 4003} {
		var ws *websocket.Conn
		var sets, controls int
		f.relay.mu.Lock()
		// A restarted relay has no routes.
		ws, sets, controls = f.relay.control, f.relay.routeSets, f.relay.controls
		f.relay.routes = map[string]string{}
		f.relay.mu.Unlock()
		go ws.Close(code, "")
		eventually(t, fmt.Sprintf("reconnect after %d", code), f.relay.with(func() bool {
			return f.relay.controls > controls && f.relay.routeSets > sets && len(f.relay.routes) == 1
		}))
	}
}

func TestRefusedCredentialStops(t *testing.T) {
	// 4001 on the live connection.
	f := newFixture(t, nil)
	f.start()
	f.relay.mu.Lock()
	ws := f.relay.control
	f.relay.mu.Unlock()
	go ws.Close(4001, "removed")
	select {
	case err := <-f.ran:
		if !errors.Is(err, ErrCredential) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still retrying")
	}
	f.relay.mu.Lock()
	defer f.relay.mu.Unlock()
	if f.relay.controls != 1 {
		t.Fatal(f.relay.controls, "connections")
	}

	// 401 on connecting.
	g := newFixture(t, func(c *Config) { c.Credential = "wrong" })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := g.host.Run(ctx); !errors.Is(err, ErrCredential) {
		t.Fatal(err)
	}
}

func TestTooManyOrBadTunnels(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	f.relay.tell(`{"type":"open","tunnel":"../routes"}`)
	f.host.mu.Lock()
	f.host.tunnels = maxTunnels
	f.host.mu.Unlock()
	f.relay.tell(`{"type":"open","tunnel":"t99"}`)
	eventually(t, "the reject", f.relay.with(func() bool {
		return len(f.relay.rejected) == 1 && strings.Contains(f.relay.rejected[0], `"reject"`) && strings.Contains(f.relay.rejected[0], "t99")
	}))
}

func TestUnreadableIdentityIsNotReplaced(t *testing.T) {
	f := newFixture(t, nil)
	cfg := f.cfg
	seed := filepath.Join(cfg.StateDir, "identity", "mldsa.seed")
	if err := os.WriteFile(seed, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("started with damaged keys")
	}
	if b, err := os.ReadFile(seed); err != nil || string(b) != "damaged" {
		t.Fatal("the key was replaced", err)
	}
	cfg.StateDir = t.TempDir()
	if _, err := New(cfg); err == nil {
		t.Fatal("started with no keys")
	}
}
