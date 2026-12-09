package tunnel

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

const (
	credential = "host-credential"
	pollCode   = "poll-code-1234"
)

// relay is section 8 as far as a host sees it, kept in memory. It records what
// it copies.
type relay struct {
	t   *testing.T
	srv *httptest.Server

	mu         sync.Mutex
	control    *websocket.Conn
	controls   int
	routes     map[string]string // routeId -> hash
	routeSets  int
	rendezvous string
	waiting    map[string]chan *websocket.Conn
	next       int
	seen       bytes.Buffer
	rejected   []string
	largest    int
	refuse     int // status for control dials, 0 to accept
	registered int
	noRegister string // why registering is refused, "" to accept
	asked      string // the last registration's body

	// A relay that wants a verified email (magiclink.go in the relay).
	needVerified bool
	verified     bool
	startStatus  int           // status for register/start, 0 to accept
	pollStatus   int           // status for register/status, 0 to answer
	startTTL     time.Duration // how long a registration lasts, 0 for an hour
	starts       int
	polls        int
	sawCode      string // the verification code a registration sent
}

func newRelay(t *testing.T) *relay {
	r := &relay{t: t, routes: map[string]string{}, waiting: map[string]chan *websocket.Conn{}}
	mux := http.NewServeMux()
	host := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			if req.Header.Get("Authorization") != "Bearer "+credential {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			f(w, req)
		}
	}
	mux.HandleFunc("GET /api/ide/v1/host/control", host(r.handleControl))
	mux.HandleFunc("GET /api/ide/v1/host/tunnels/{id}", host(r.handleTunnel))
	mux.HandleFunc("PUT /api/ide/v1/host/routes", host(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Routes *[]struct{ RouteID, Hash string }
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Routes == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.routes = map[string]string{}
		for _, rt := range *body.Routes {
			r.routes[rt.RouteID] = rt.Hash
		}
		r.routeSets++
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("PUT /api/ide/v1/host/rendezvous", host(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Hash       string
			TTLSeconds int
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.rendezvous = body.Hash
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("DELETE /api/ide/v1/host/rendezvous", host(func(w http.ResponseWriter, _ *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.rendezvous = ""
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /api/v1/register/start", func(w http.ResponseWriter, req *http.Request) {
		var body struct{ MatchCode bool }
		_ = json.NewDecoder(req.Body).Decode(&body)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.starts++
		switch {
		case !r.needVerified:
			w.WriteHeader(http.StatusNotFound)
		case r.startStatus != 0:
			w.WriteHeader(r.startStatus)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "slow down, said the relay"})
		case !body.MatchCode:
			w.WriteHeader(http.StatusConflict)
		default:
			ttl := r.startTTL
			if ttl == 0 {
				ttl = time.Hour
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": pollCode, "verifyUrl": r.srv.URL + "/auth/verify#" + pollCode,
				"expiresAt": time.Now().Add(ttl), "matchCode": "ABCD1234"})
		}
	})
	mux.HandleFunc("GET /api/v1/register/status", func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.polls++
		if req.Header.Get("Authorization") != "Bearer "+pollCode {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.pollStatus != 0 {
			w.WriteHeader(r.pollStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"verified": r.verified, "expiresAt": time.Now().Add(time.Hour)})
	})
	mux.HandleFunc("POST /api/v1/hosts", func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.asked = string(body)
		var asked struct {
			Join, VerificationCode string
		}
		_ = json.Unmarshal(body, &asked)
		r.sawCode = asked.VerificationCode
		if r.needVerified && asked.Join == "" && asked.VerificationCode != pollCode {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "this relay needs a verified email to create an account"})
			return
		}
		if r.noRegister != "" {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": r.noRegister})
			return
		}
		r.registered++
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"token": credential})
	})
	mux.HandleFunc("GET /api/v1/host/account", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"email":"d***@example.com"}`)
	})
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	return r
}

func (r *relay) handleControl(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	status := r.refuse
	r.mu.Unlock()
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	ws, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	r.mu.Lock()
	old := r.control
	r.control = ws
	r.controls++
	r.mu.Unlock()
	if old != nil {
		go old.Close(4002, "replaced")
	}
	for {
		_, data, err := ws.Read(context.Background())
		if err != nil {
			return
		}
		r.mu.Lock()
		r.rejected = append(r.rejected, string(data))
		r.mu.Unlock()
	}
}

func (r *relay) handleTunnel(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	ch := r.waiting[req.PathValue("id")]
	delete(r.waiting, req.PathValue("id"))
	r.mu.Unlock()
	if ch == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	ws, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(maxMessage)
	done := make(chan struct{})
	ch <- ws
	ch <- nil // taken
	<-done
}

// tell writes to the host's control connection.
func (r *relay) tell(msg string) {
	r.t.Helper()
	r.mu.Lock()
	ws := r.control
	r.mu.Unlock()
	if err := ws.Write(context.Background(), websocket.MessageText, []byte(msg)); err != nil {
		r.t.Fatal(err)
	}
}

// connect is a device's socket joined to a new tunnel. extra is what the relay
// claims in its open message.
func (r *relay) connect(extra string) net.Conn {
	r.t.Helper()
	ch := make(chan *websocket.Conn)
	r.mu.Lock()
	r.next++
	id := fmt.Sprintf("t%d", r.next)
	r.waiting[id] = ch
	r.mu.Unlock()
	r.tell(`{"type":"open","tunnel":"` + id + `",` + extra + `}`)
	var host *websocket.Conn
	select {
	case host = <-ch:
		<-ch
	case <-time.After(5 * time.Second):
		r.t.Fatal("the host did not dial the tunnel")
	}
	device, relayEnd := net.Pipe()
	copyDone := func() {
		relayEnd.Close()
		host.CloseNow()
	}
	go func() {
		defer copyDone()
		for {
			_, data, err := host.Read(context.Background())
			if err != nil {
				return
			}
			r.record(data)
			if _, err := relayEnd.Write(data); err != nil {
				return
			}
		}
	}()
	go func() {
		defer copyDone()
		buf := make([]byte, maxMessage)
		for {
			n, err := relayEnd.Read(buf)
			if err != nil {
				return
			}
			r.record(buf[:n])
			if host.Write(context.Background(), websocket.MessageBinary, buf[:n]) != nil {
				return
			}
		}
	}()
	r.t.Cleanup(func() { device.Close(); copyDone() })
	return device
}

func (r *relay) record(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen.Write(b)
	r.largest = max(r.largest, len(b))
}

func (r *relay) with(f func() bool) func() bool {
	return func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return f()
	}
}

type taggedKey struct{}

func hashOf(secret string) string {
	sum := sha512.Sum384([]byte(secret))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type device struct {
	keys     secure.PublicKeys
	verified bool
	role     proto.Role
}

// devices is a device list.
type devices struct {
	mu   sync.Mutex
	list []device
	live map[string][]io.Closer
}

func (d *devices) find(mk []byte) (device, bool) {
	for _, e := range d.list {
		if bytes.Equal(e.keys.MLDSA, mk) {
			return e, true
		}
	}
	return device{}, false
}

func (d *devices) Known(mk []byte) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.find(mk)
	return e.keys.Ed25519, ok
}

func (d *devices) Admit(peer secure.PublicKeys, c io.Closer) (secure.Admission, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.find(peer.MLDSA)
	if !ok || !e.keys.Equal(peer) {
		return secure.Admission{}, errors.New("not listed")
	}
	d.live[string(peer.MLDSA)] = append(d.live[string(peer.MLDSA)], c)
	return secure.Admission{Verified: e.verified, Role: e.role}, nil
}

// revoke closes the device's connections under the lock, as trust does.
func (d *devices) revoke(id *secure.Identity) {
	d.mu.Lock()
	defer d.mu.Unlock()
	mk := id.Public().MLDSA
	for i, e := range d.list {
		if bytes.Equal(e.keys.MLDSA, mk) {
			d.list = append(d.list[:i], d.list[i+1:]...)
			break
		}
	}
	for _, c := range d.live[string(mk)] {
		c.Close()
	}
}

func newIdentity(t *testing.T) *secure.Identity {
	t.Helper()
	signer, err := secure.NewSigner(secure.NewSeed())
	if err != nil {
		t.Fatal(err)
	}
	id, err := secure.NewIdentity(secure.NewSeed(), signer)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type fixture struct {
	t       *testing.T
	relay   *relay
	list    *devices
	host    *Host
	hostID  *secure.Identity
	cfg     Config
	cancel  context.CancelFunc
	ran     chan error
	mu      sync.Mutex
	delays  []time.Duration
	calls   []string
	refused []secure.Reason
	routes  []Route
}

func newFixture(t *testing.T, change func(*Config)) *fixture {
	t.Helper()
	f := &fixture{t: t, relay: newRelay(t), list: &devices{live: map[string][]io.Closer{}}}
	dir := t.TempDir()
	id, err := secure.EnsureHostIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.hostID = id
	srv := api.New(api.Options{Machine: "build-01"})
	note := func(name string) api.Handler {
		return func(ctx context.Context, _ *api.Conn, _ json.RawMessage) (any, error) {
			remote := ctx.Value(taggedKey{}) != nil
			f.mu.Lock()
			defer f.mu.Unlock()
			f.calls = append(f.calls, fmt.Sprintf("%s remote=%v", name, remote))
			return proto.Empty{}, nil
		}
	}
	for _, m := range []string{"projects.list", "projects.close", "devices.list", "devices.revoke", "devices.setRole", "devices.startPairing"} {
		srv.Handle(m, note(m))
	}
	f.routes = []Route{{ID: "r1", Hash: hashOf("token")}}
	f.cfg = Config{
		RelayURL: f.relay.srv.URL, Credential: credential, StateDir: dir,
		Devices: f.list, API: srv,
		Routes: func() []Route {
			f.mu.Lock()
			defer f.mu.Unlock()
			return append([]Route(nil), f.routes...)
		},
		Context: func(ctx context.Context, peer secure.PublicKeys) context.Context {
			return context.WithValue(ctx, taggedKey{}, peer)
		},
		OnRefused: func(err error) {
			var r *secure.Refusal
			if !errors.As(err, &r) {
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			f.refused = append(f.refused, r.Reason)
		},
	}
	if change != nil {
		change(&f.cfg)
	}
	if f.host, err = New(f.cfg); err != nil {
		t.Fatal(err)
	}
	// Backoff delays are noted and not waited out.
	f.host.wait = func(ctx context.Context, d time.Duration) bool {
		f.mu.Lock()
		f.delays = append(f.delays, d)
		f.mu.Unlock()
		select {
		case <-time.After(10 * time.Millisecond):
			return true
		case <-ctx.Done():
			return false
		}
	}
	return f
}

func (f *fixture) start() {
	f.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel, f.ran = cancel, make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.ran <- f.host.Run(ctx)
	}()
	f.t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			f.t.Error("Run did not return")
		}
	})
	eventually(f.t, "the first route set", f.relay.with(func() bool { return f.relay.routeSets > 0 }))
}

func (f *fixture) pair(role proto.Role) *secure.Identity {
	id := newIdentity(f.t)
	f.list.mu.Lock()
	defer f.list.mu.Unlock()
	f.list.list = append(f.list.list, device{id.Public(), true, role})
	return id
}

func (f *fixture) dial(raw net.Conn, id *secure.Identity) (*secure.Conn, proto.Role, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return secure.Dial(ctx, raw, id, f.hostID.Public(), secure.Timing{})
}

type client struct {
	t *testing.T
	c *secure.Conn
	n uint64
}

func (f *fixture) client(id *secure.Identity) *client {
	f.t.Helper()
	c, _, err := f.dial(f.relay.connect(`"routeId":"r1"`), id)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { c.Close() })
	cl := &client{t: f.t, c: c}
	if resp := cl.call("hello", proto.HelloParams{Major: proto.Major}); resp.Error != nil {
		f.t.Fatal(resp.Error)
	}
	return cl
}

func (c *client) send(method string, params any) uint64 {
	c.t.Helper()
	c.n++
	p, _ := json.Marshal(params)
	body, _ := json.Marshal(proto.Request{ID: c.n, Method: method, Params: p})
	msg, err := proto.Frame{Type: proto.FrameControl, Payload: body}.Encode()
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.c.Write(ctx, msg); err != nil {
		c.t.Fatal(err)
	}
	return c.n
}

func (c *client) read() (proto.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var resp proto.Response
	msg, err := c.c.Read(ctx)
	if err != nil {
		return resp, err
	}
	f, err := proto.Decode(msg)
	if err != nil {
		return resp, err
	}
	return resp, json.Unmarshal(f.Payload, &resp)
}

func (c *client) call(method string, params any) proto.Response {
	c.t.Helper()
	id := c.send(method, params)
	resp, err := c.read()
	if err != nil || resp.ID != id {
		c.t.Fatalf("%s: %v (answer %d to %d)", method, err, resp.ID, id)
	}
	return resp
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out waiting for " + what)
		}
	}
}

func isClosed(c *secure.Conn) bool {
	select {
	case <-c.Done():
		return true
	default:
		return false
	}
}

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

// Milestone 2 serves the grant methods over the tunnel; ide/internal/trust
// checks the proof each needs. The tunnel only marks whose connection it is.
func TestGrantMethodsReachTheAPI(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	c := f.client(f.pair(proto.RoleOwner))
	for _, m := range []string{"devices.startPairing", "devices.setRole"} {
		if resp := c.call(m, proto.Empty{}); resp.Error != nil {
			t.Fatal(m, resp.Error)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if want := "[devices.startPairing remote=true devices.setRole remote=true]"; fmt.Sprint(f.calls) != want {
		t.Fatal(f.calls)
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

// Eight connections may wait for their handshake at once. The host takes a
// connection's place when it starts on it, which can be after connect has
// returned, so which of nine is refused is not fixed: exactly one is.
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
	// On a slow enough run the eight may also reach the bind timeout; only
	// the busy refusals count here.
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

func TestBackoffGrowsAndIsCapped(t *testing.T) {
	f := newFixture(t, nil)
	f.relay.refuse = http.StatusServiceUnavailable
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- f.host.Run(ctx) }()
	eventually(t, "ten tries", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.delays) >= 10 })
	cancel()
	<-done
	for i, d := range f.delays[:10] {
		step := min(time.Second<<i, time.Minute)
		if d < max(step/2, time.Second) || d > step {
			t.Errorf("delay %d is %v, step %v", i, d, step)
		}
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

func TestRelayURL(t *testing.T) {
	f := newFixture(t, nil)
	for url, ok := range map[string]bool{
		"https://relay.example": true, "http://127.0.0.1:8080": true, "http://localhost": true,
		"http://relay.example": false, "https://user@relay.example": false, "https://relay.example/x": false,
		"wss://relay.example": false, "": false,
	} {
		cfg := f.cfg
		cfg.RelayURL = url
		if _, err := New(cfg); (err == nil) != ok {
			t.Errorf("%q: %v", url, err)
		}
	}
}
