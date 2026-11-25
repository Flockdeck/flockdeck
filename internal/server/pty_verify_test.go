package server

import (
	"context"
	"crypto/ecdh"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jmwri/flockdeck/internal/e2e"
	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

// A full device whose key the desk has not marked verified may watch a
// terminal and is not let type into it, which is the rule /ws/sealed applies
// before it says anything at all. That a verified device does type is
// TestPTYEndToEndEncryptsWhenBothSidesHaveAKey.
func TestPTYTakesNoInputFromAnUnverifiedFullDevice(t *testing.T) {
	srv, ws := newTestServer(t)
	paneID, ok := ask(srv, func() string { return ws.CurrentTab().Focus })
	if !ok || paneID == "" {
		t.Fatal("could not find the test pane")
	}
	hostPriv, err := e2e.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	devicePriv, err := e2e.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	key := devicePriv.PublicKey().Bytes()
	fake := &approvalsFake{
		e2eFakeRemote: e2eFakeRemote{
			capable:   map[string]bool{"d1": true},
			hostPriv:  hostPriv,
			devicePub: map[string]*ecdh.PublicKey{"d1": devicePriv.PublicKey()},
		},
		keys:   map[string][]byte{"d1": key},
		states: map[string]remote.VerifyState{},
	}
	srv.SetRemote(fake)
	putAccess(t, srv, "d1", store.DeviceAccess{Role: store.RoleFull})

	ts := remoteServer(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Origin", ts.URL)
	h.Set("Flockdeck-Remote-Device", "d1")
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/pty?id="+paneID,
		&websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("dial pty through the tunnel: %v", err)
	}
	conn.SetReadLimit(16 << 20)
	defer conn.CloseNow()

	dh, hello, err := e2e.StartDeviceHandshake(devicePriv, hostPriv.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, hello); err != nil {
		t.Fatal(err)
	}
	_, response, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read the handshake response: %v", err)
	}
	sess, err := dh.Finish(response)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, sealCtl(t, sess, map[string]any{
		"resize": map[string]int{"cols": 80, "rows": 24},
	})); err != nil {
		t.Fatal(err)
	}

	// Typed before the key is verified: thrown away.
	blocked := fmt.Sprintf("blockedmark%d", time.Now().UnixNano())
	if err := conn.Write(ctx, websocket.MessageBinary, sealKeys(sess, "echo "+blocked+"\n")); err != nil {
		t.Fatal(err)
	}
	// Whatever the pane prints in the next while is read; a typed line would
	// have been echoed by then.
	var seen strings.Builder
	quiet, stop := context.WithTimeout(ctx, 2*time.Second)
	for {
		_, frame, err := conn.Read(quiet)
		if err != nil {
			break
		}
		if tag, payload := openFrame(t, sess, frame); tag == 0 {
			seen.Write(payload)
		}
	}
	stop()
	if strings.Contains(seen.String(), blocked) {
		t.Fatalf("what an unverified device typed reached the pane: %s", seen.String())
	}
}

func TestPTYReadOnlyReasonIsInFixedWords(t *testing.T) {
	r, m := ptyReadOnlyReason(store.DeviceAccess{Role: store.RoleFull}, ptyKeyUnverified)
	if r != "verify" || !strings.Contains(m, "not verified") {
		t.Errorf("an unverified full device was given %q, %q", r, m)
	}
	r, _ = ptyReadOnlyReason(store.DeviceAccess{Role: store.RoleViewer, WatchPanes: true}, ptyKeyVerified)
	if r != "role" {
		t.Errorf("a viewer was given %q, want role", r)
	}
}

// scriptedKeys is an approvalsFake whose roster answers can be scripted: the
// keys it gives by the number of the ask, and a count of asks.
type scriptedKeys struct {
	*approvalsFake
	mu    sync.Mutex
	asks  int
	reply func(n int, own []byte) ([]byte, bool)
}

func (f *scriptedKeys) E2EDeviceKey(ctx context.Context, device string, o remote.KeyOrigin) ([]byte, bool) {
	f.mu.Lock()
	f.asks++
	n := f.asks
	f.mu.Unlock()
	if f.reply == nil {
		return f.approvalsFake.E2EDeviceKey(ctx, device, o)
	}
	own, _ := f.approvalsFake.E2EDeviceKey(ctx, device, o)
	return f.reply(n, own)
}

type ptyTerm struct {
	srv     *Server
	paneID  string
	conn    *websocket.Conn
	sess    *e2e.Session
	ctx     context.Context
	devKey  []byte
	hostKey *ecdh.PrivateKey
}

// openPTY starts a terminal socket through the tunnel for device d1, a full
// device whose end-to-end handshake works, with the roster answering as
// reply says (nil: the key it has). The handshake is made, and a resize sent.
func openPTY(t *testing.T, reply func(n int, own []byte) ([]byte, bool), verified bool, recheck time.Duration) *ptyTerm {
	t.Helper()
	srv, ws := newTestServer(t)
	srv.ptyRecheck = recheck
	paneID, ok := ask(srv, func() string { return ws.CurrentTab().Focus })
	if !ok || paneID == "" {
		t.Fatal("could not find the test pane")
	}
	hostPriv, err := e2e.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	devicePriv, err := e2e.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	key := devicePriv.PublicKey().Bytes()
	base := &approvalsFake{
		e2eFakeRemote: e2eFakeRemote{
			capable:   map[string]bool{"d1": true},
			hostPriv:  hostPriv,
			devicePub: map[string]*ecdh.PublicKey{"d1": devicePriv.PublicKey()},
		},
		keys:   map[string][]byte{"d1": key},
		states: map[string]remote.VerifyState{},
	}
	if verified {
		base.setState("d1", key, remote.Verified)
	}
	srv.SetRemote(&scriptedKeys{approvalsFake: base, reply: reply})
	putAccess(t, srv, "d1", store.DeviceAccess{Role: store.RoleFull})

	ts := remoteServer(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	h := http.Header{}
	h.Set("Origin", ts.URL)
	h.Set("Flockdeck-Remote-Device", "d1")
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/pty?id="+paneID,
		&websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("dial pty through the tunnel: %v", err)
	}
	conn.SetReadLimit(16 << 20)
	t.Cleanup(func() { conn.CloseNow() })
	dh, hello, err := e2e.StartDeviceHandshake(devicePriv, hostPriv.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, hello); err != nil {
		t.Fatal(err)
	}
	_, response, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read the handshake response: %v", err)
	}
	sess, err := dh.Finish(response)
	if err != nil {
		t.Fatal(err)
	}
	return &ptyTerm{srv: srv, paneID: paneID, conn: conn, sess: sess, ctx: ctx, devKey: key, hostKey: hostPriv}
}

// typedFor sends a marked line and reads for up to d. It reports whether the
// pane echoed the line, and why the read ended: nil when d ran out (which
// closes the connection) or the echo arrived and stopOnEcho was set.
func (p *ptyTerm) typedFor(t *testing.T, d time.Duration, stopOnEcho bool) (bool, error) {
	t.Helper()
	mark := fmt.Sprintf("mark%d", time.Now().UnixNano())
	_ = p.conn.Write(p.ctx, websocket.MessageBinary, sealKeys(p.sess, "echo "+mark+"\n"))
	var seen strings.Builder
	quiet, stop := context.WithTimeout(p.ctx, d)
	defer stop()
	for {
		_, frame, err := p.conn.Read(quiet)
		if err != nil {
			return strings.Contains(seen.String(), mark), err
		}
		if tag, payload := openFrame(t, p.sess, frame); tag == 0 {
			seen.Write(payload)
			if stopOnEcho && strings.Contains(seen.String(), mark) {
				return true, nil
			}
		}
	}
}

func (p *ptyTerm) typed(t *testing.T) bool {
	echoed, _ := p.typedFor(t, 3*time.Second, true)
	return echoed
}

func (p *ptyTerm) typedUntilClosed(t *testing.T) (bool, error) {
	return p.typedFor(t, 3*time.Second, false)
}

// A key replaced after the socket opened and before the handshake is not one
// whose verification carries: the roster the handshake read is not the one the
// socket was checked against.
func TestPTYClosesWhenTheKeyChangesBetweenOpenAndHandshake(t *testing.T) {
	other, err := e2e.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	p := openPTY(t, func(n int, own []byte) ([]byte, bool) {
		if n == 1 {
			return own, true
		}
		return other.PublicKey().Bytes(), true
	}, true, time.Hour)
	echoed, err := p.typedUntilClosed(t)
	if echoed {
		t.Fatal("a key swapped before the handshake was served on the old key's verification")
	}
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("the socket was not closed for the changed key: %v", err)
	}
}

// A device paired again under the same id while its terminal is open holds a
// key the socket was not made with: the socket ends, as /ws/sealed's does.
func TestPTYClosesWhenTheDeviceIsPairedAgainWhileOpen(t *testing.T) {
	other, err := e2e.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	var swapped atomic.Bool
	p := openPTY(t, func(n int, own []byte) ([]byte, bool) {
		if swapped.Load() {
			return other.PublicKey().Bytes(), true
		}
		return own, true
	}, true, 30*time.Millisecond)
	swapped.Store(true)
	deadline, stop := context.WithTimeout(p.ctx, 5*time.Second)
	defer stop()
	for {
		_, _, err := p.conn.Read(deadline)
		if err == nil {
			continue
		}
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Fatalf("the socket ended without the changed-key close: %v", err)
		}
		return
	}
}

// One roster lookup that fails, at open and at the handshake, does not leave a
// verified device unable to type for the life of the socket: the next
// keystroke asks again.
func TestPTYAsksAgainOnAKeystrokeAfterARosterFailure(t *testing.T) {
	p := openPTY(t, func(n int, own []byte) ([]byte, bool) {
		if n <= 2 {
			return nil, false
		}
		return own, true
	}, true, time.Hour)
	if !p.typed(t) {
		t.Fatal("a verified device stayed read-only after the roster answered again")
	}
}

func TestPTYUncheckedKeyHasItsOwnWords(t *testing.T) {
	r, m := ptyReadOnlyReason(store.DeviceAccess{Role: store.RoleFull}, ptyKeyUnchecked)
	if r != "check" || !strings.Contains(m, "Could not check") {
		t.Errorf("an unchecked key was given %q, %q", r, m)
	}
}

// Unpairing a device from the desk ends its open sockets, not only its
// listing.
func TestUnpairingEndsADevicesOpenSockets(t *testing.T) {
	fake := newVerifyRemote(t, `[]`, "")
	srv, _ := newTestServer(t)
	srv.SetRemote(fake)
	cut := make(chan struct{})
	defer srv.sockets.add("d1", func() { close(cut) })()
	desk := dialControl(t, srv)
	sendCmd(t, desk, command{Cmd: "remoteRevoke", ID: "d1"})
	select {
	case <-cut:
	case <-time.After(5 * time.Second):
		t.Fatal("the unpaired device's socket was left open")
	}
}

func TestPTYBaselineVerifiedDeviceTypes(t *testing.T) {
	p := openPTY(t, nil, true, time.Hour)
	if !p.typed(t) {
		t.Fatal("a verified device did not type")
	}
}
