package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/internal/e2e"
	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

func (f *e2eFakeRemote) E2ERespondOn(_ context.Context, ch e2e.Channel, deviceID string, _ remote.KeyOrigin, hello []byte) (*e2e.Session, []byte, error) {
	pub := f.devicePub[deviceID]
	if pub == nil {
		return nil, nil, remote.ErrNoE2EKey
	}
	return e2e.RespondHostHandshakeOn(ch, f.hostPriv, pub, hello)
}

// ctlEnv is a sealedEnv whose rechecks come often enough to wait for.
func ctlEnv(t *testing.T) *sealedEnv {
	t.Helper()
	srv, _ := newTestServer(t)
	srv.ptyRecheck = 50 * time.Millisecond
	return newSealedEnvFor(t, srv)
}

func (e *sealedEnv) ctlHeader(device string) http.Header {
	h := e.header(device)
	h.Set("Flockdeck-Remote-Origin", "desk")
	return h
}

func (e *sealedEnv) ctlURL(path string) string {
	return "ws" + strings.TrimPrefix(e.ts.URL, "http") + path
}

func (e *sealedEnv) ctlDial(t *testing.T, path string, h http.Header) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, e.ctlURL(path), &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("dial %s: %v", path, err)
	}
	conn.SetReadLimit(16 << 20)
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

type ctlWindow struct {
	t    *testing.T
	conn *websocket.Conn
	sess *e2e.Session
}

func ctlWrite(conn *websocket.Conn, typ websocket.MessageType, data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return conn.Write(ctx, typ, data)
}

func ctlRead(conn *websocket.Conn) (websocket.MessageType, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return conn.Read(ctx)
}

// ctlShake runs the device's side of the handshake on ch, and sends nothing more.
func (e *sealedEnv) ctlShake(t *testing.T, device string, ch e2e.Channel) *ctlWindow {
	t.Helper()
	conn := e.ctlDial(t, "/ws/control-e2e", e.ctlHeader(device))
	dh, hello, err := e2e.StartDeviceHandshakeOn(ch, e.devs[device].priv, e.hostPub)
	if err != nil {
		t.Fatal(err)
	}
	if err := ctlWrite(conn, websocket.MessageBinary, hello); err != nil {
		t.Fatalf("send hello: %v", err)
	}
	_, resp, err := ctlRead(conn)
	if err != nil {
		t.Fatalf("read the handshake response: %v", err)
	}
	sess, err := dh.Finish(resp)
	if err != nil {
		t.Fatal(err)
	}
	return &ctlWindow{t: t, conn: conn, sess: sess}
}

// ctlOpen is a window let in: handshake, clientHello, and the server's hello.
func (e *sealedEnv) ctlOpen(t *testing.T, device string) (*ctlWindow, map[string]any) {
	t.Helper()
	w := e.ctlShake(t, device, e2e.ChannelControl)
	w.send(map[string]any{"type": "clientHello", "api": map[string]int{"major": APIMajor}})
	return w, w.readType("hello")
}

func (w *ctlWindow) seal(v any) []byte {
	return sealCtl(w.t, w.sess, v)
}

func (w *ctlWindow) send(v any) {
	w.t.Helper()
	if err := ctlWrite(w.conn, websocket.MessageBinary, w.seal(v)); err != nil {
		w.t.Fatalf("send: %v", err)
	}
}

func (w *ctlWindow) readType(typ string) map[string]any {
	w.t.Helper()
	for {
		kind, frame, err := ctlRead(w.conn)
		if err != nil {
			w.t.Fatalf("waiting for %s: %v", typ, err)
		}
		if kind != websocket.MessageBinary {
			w.t.Fatalf("a %v frame from the host", kind)
		}
		tag, payload := openFrame(w.t, w.sess, frame)
		if tag != e2eTagText {
			w.t.Fatalf("tag %d from the host", tag)
		}
		var m map[string]any
		if err := json.Unmarshal(payload, &m); err != nil {
			w.t.Fatal(err)
		}
		if m["type"] == typ {
			return m
		}
	}
}

// ctlEnds reads until the socket is closed by the host, and fails if it stays open.
func ctlEnds(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("the socket stayed open")
			}
			return
		}
	}
}

// ctlServesNothing reads a socket that must end without one frame from the host.
func ctlServesNothing(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	if _, data, err := ctlRead(conn); err == nil {
		t.Fatalf("the host sent %d bytes", len(data))
	}
}

func (e *sealedEnv) clientCount() int {
	e.srv.mu.Lock()
	defer e.srv.mu.Unlock()
	return len(e.srv.clients)
}

func TestControlE2ECarriesTheControlSocket(t *testing.T) {
	e := ctlEnv(t)
	w, hello := e.ctlOpen(t, "full")
	if hello["remote"] != true {
		t.Errorf("hello is not marked remote: %v", hello["remote"])
	}
	w.readType("state")
	// A command goes in and its answer comes back, sealed.
	w.send(command{Cmd: "noSuchCommand"})
	if m := w.readType("unsupported"); m["cmd"] != "noSuchCommand" {
		t.Errorf("unsupported = %v", m)
	}
}

// Nothing the plain socket refuses a relay window is let through here yet.
func TestControlE2ELiftsNothing(t *testing.T) {
	e := ctlEnv(t)
	for name := range relayRefusedCommands {
		c := &controlClient{remote: true, device: "full", deskOrigin: true, enc: &controlE2E{}}
		if c.liftsRelayRefusal(name) {
			t.Errorf("%s is lifted on the encrypted control socket", name)
		}
	}
	w, _ := e.ctlOpen(t, "full")
	w.send(command{Cmd: "remoteRevoke", ID: "fresh"})
	if m := w.readType("notice"); m["error"] != true {
		t.Errorf("remoteRevoke was not refused: %v", m)
	}
}

func TestControlE2ERefusesWhoeverItShould(t *testing.T) {
	e := ctlEnv(t)

	// Local requests, wrong or missing headers: no upgrade.
	local := httptest.NewServer(e.srv.mux)
	t.Cleanup(local.Close)
	lts := local.URL
	for name, tc := range map[string]struct {
		url string
		h   http.Header
	}{
		"local":      {"ws" + strings.TrimPrefix(lts, "http") + "/ws/control-e2e", http.Header{"Origin": {lts}, "Flockdeck-Remote-Device": {"full"}, "Flockdeck-Remote-Origin": {"desk"}}},
		"no origin":  {e.ctlURL("/ws/control-e2e"), hdrDel(e.ctlHeader("full"), "Origin")},
		"no desk":    {e.ctlURL("/ws/control-e2e"), hdrDel(e.ctlHeader("full"), "Flockdeck-Remote-Origin")},
		"no device":  {e.ctlURL("/ws/control-e2e"), hdrDel(e.ctlHeader("full"), "Flockdeck-Remote-Device")},
		"bad device": {e.ctlURL("/ws/control-e2e"), e.ctlHeader("a/../b")},
		"foreign":    {e.ctlURL("/ws/control-e2e"), hdrSet(e.ctlHeader("full"), "Origin", "https://evil.example")},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		conn, _, err := websocket.Dial(ctx, tc.url, &websocket.DialOptions{HTTPHeader: tc.h})
		cancel()
		if err == nil {
			conn.CloseNow()
			t.Errorf("%s: upgraded", name)
		}
	}

	// Devices that are upgraded and then closed before a byte is served.
	for _, device := range []string{"fresh", "viewer", "watcher", "nokey", "stranger"} {
		ctlServesNothing(t, e.ctlDial(t, "/ws/control-e2e", e.ctlHeader(device)))
	}
	if n := e.clientCount(); n != 0 {
		t.Errorf("%d windows registered", n)
	}
}

// A relay that joins a socket the browser believes is a terminal to this route
// gets nothing: the keys differ.
func TestControlE2ERefusesATerminalSession(t *testing.T) {
	e := ctlEnv(t)
	w := e.ctlShake(t, "full", e2e.ChannelTerminal)
	w.send(map[string]any{"type": "clientHello"})
	ctlServesNothing(t, w.conn)
	if n := e.clientCount(); n != 0 {
		t.Errorf("%d windows registered", n)
	}
}

// Someone who holds no private key, and a relay replaying a recorded window,
// are served nothing.
func TestControlE2EWantsAFirstFrameThatOpens(t *testing.T) {
	e := ctlEnv(t)
	for name, first := range map[string]func(w *ctlWindow) (websocket.MessageType, []byte){
		"plaintext": func(*ctlWindow) (websocket.MessageType, []byte) {
			return websocket.MessageText, []byte(`{"type":"clientHello"}`)
		},
		"plaintext binary": func(*ctlWindow) (websocket.MessageType, []byte) {
			return websocket.MessageBinary, []byte(`{"type":"clientHello"}`)
		},
		"a command": func(w *ctlWindow) (websocket.MessageType, []byte) {
			return websocket.MessageBinary, w.seal(command{Cmd: "save"})
		},
		"clientHello with a command": func(w *ctlWindow) (websocket.MessageType, []byte) {
			return websocket.MessageBinary, w.seal(map[string]any{"type": "clientHello", "cmd": "save"})
		},
		"binary tag": func(w *ctlWindow) (websocket.MessageType, []byte) {
			return websocket.MessageBinary, sealKeys(w.sess, `{"type":"clientHello"}`)
		},
		"unknown tag": func(w *ctlWindow) (websocket.MessageType, []byte) {
			return websocket.MessageBinary, w.sess.Seal(append([]byte{7}, `{"type":"clientHello"}`...))
		},
		"another socket's frame": func(*ctlWindow) (websocket.MessageType, []byte) {
			old := e.ctlShake(t, "full", e2e.ChannelControl)
			return websocket.MessageBinary, old.seal(map[string]any{"type": "clientHello"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := e.ctlShake(t, "full", e2e.ChannelControl)
			typ, data := first(w)
			if err := ctlWrite(w.conn, typ, data); err != nil {
				t.Fatal(err)
			}
			ctlServesNothing(t, w.conn)
		})
	}
}

func TestControlE2EBadFrameClosesTheSocket(t *testing.T) {
	e := ctlEnv(t)
	for name, send := range map[string]func(w *ctlWindow){
		"plaintext": func(w *ctlWindow) {
			_ = ctlWrite(w.conn, websocket.MessageText, []byte(`{"cmd":"save"}`))
		},
		"replayed": func(w *ctlWindow) {
			f := w.seal(command{Cmd: "noSuchCommand"})
			_ = ctlWrite(w.conn, websocket.MessageBinary, f)
			_ = ctlWrite(w.conn, websocket.MessageBinary, f)
		},
		"out of order": func(w *ctlWindow) {
			w.seal(command{Cmd: "noSuchCommand"})
			_ = ctlWrite(w.conn, websocket.MessageBinary, w.seal(command{Cmd: "noSuchCommand"}))
		},
		"altered": func(w *ctlWindow) {
			f := w.seal(command{Cmd: "noSuchCommand"})
			f[len(f)-1] ^= 1
			_ = ctlWrite(w.conn, websocket.MessageBinary, f)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, _ := e.ctlOpen(t, "full")
			send(w)
			ctlEnds(t, w.conn)
		})
	}
}

func TestControlE2EIsCutWhenTheRightGoes(t *testing.T) {
	for name, take := range map[string]func(t *testing.T, e *sealedEnv){
		"unverified": func(_ *testing.T, e *sealedEnv) {
			e.fake.kmu.Lock()
			defer e.fake.kmu.Unlock()
			delete(e.fake.states, vk("full", e.fake.keys["full"]))
		},
		"viewer": func(t *testing.T, e *sealedEnv) {
			putAccess(t, e.srv, "full", store.DeviceAccess{Role: store.RoleViewer, WatchPanes: true})
		},
		"rekeyed": func(_ *testing.T, e *sealedEnv) {
			e.fake.kmu.Lock()
			defer e.fake.kmu.Unlock()
			e.fake.keys["full"] = e.fake.keys["fresh"]
		},
		"off the roster": func(_ *testing.T, e *sealedEnv) {
			e.fake.kmu.Lock()
			defer e.fake.kmu.Unlock()
			delete(e.fake.keys, "full")
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := ctlEnv(t)
			w, _ := e.ctlOpen(t, "full")
			take(t, e)
			ctlEnds(t, w.conn)
		})
	}
}

// The desk's record is read before a command is run, not only on the tick.
func TestControlE2EChecksBeforeEachCommand(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.ptyRecheck = time.Hour
	e := newSealedEnvFor(t, srv)
	w, _ := e.ctlOpen(t, "full")
	w.readType("state")
	e.fake.kmu.Lock()
	delete(e.fake.states, vk("full", e.fake.keys["full"]))
	e.fake.kmu.Unlock()
	w.send(command{Cmd: "noSuchCommand"})
	ctlEnds(t, w.conn)
}

func TestControlE2ELimitsSocketsPerDevice(t *testing.T) {
	e := ctlEnv(t)
	for range controlE2EPerDevice {
		e.ctlOpen(t, "full")
	}
	ctlServesNothing(t, e.ctlDial(t, "/ws/control-e2e", e.ctlHeader("full")))
}

func TestControlE2ECapIsForDeskOriginWindowsOnly(t *testing.T) {
	e := ctlEnv(t)
	e.srv.SetRemote(hostKeyed{e.fake})
	has := func(h http.Header) bool {
		hello := nextOfType(t, e.ctlDial(t, "/ws/control", h), "hello")
		var caps []string
		for _, c := range hello["api"].(map[string]any)["caps"].([]any) {
			caps = append(caps, c.(string))
		}
		return slices.Contains(caps, capControlE2E)
	}
	if !has(e.ctlHeader("full")) {
		t.Error("a desk-origin window is not told of controlE2E")
	}
	if has(e.header("full")) {
		t.Error("a window that is not on the desk origin is told of controlE2E")
	}
	if slices.Contains(apiCaps, capControlE2E) {
		t.Error("controlE2E is in the caps every window gets")
	}
}

func hdrSet(h http.Header, key, value string) http.Header {
	h.Set(key, value)
	return h
}

func hdrDel(h http.Header, key string) http.Header {
	h.Del(key)
	return h
}

// hostKeyed is a fake with an end-to-end identity of its own, as a real host
// that can answer a handshake has.
type hostKeyed struct{ *approvalsFake }

func (h hostKeyed) E2EPublicKey() string { return e2e.EncodePublicKey(h.hostPriv.PublicKey()) }
