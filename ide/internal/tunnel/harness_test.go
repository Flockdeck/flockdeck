package tunnel

// The test harness: a relay kept in memory, a device list, and a fixture that
// runs a host against them.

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
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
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
	noRoutes   int // status for route sets, 0 to take them
	rendezvous string
	ttlSeconds int // the last rendezvous's
	opened     int // rendezvous opened
	waiting    map[string]chan *websocket.Conn
	next       int
	seen       bytes.Buffer
	rejected   []string
	largest    int
	refuse     int    // status for control dials, 0 to accept
	refuseCode string // the error code a refused dial gives, if any
	registered int
	noRegister string // why registering is refused, "" to accept
	// acceptOnRegister clears refuse once a registration succeeds: the relay
	// revoked the old credential and takes the new one.
	acceptOnRegister bool
	// revokeOnConnect closes every control connection with 4001 once it is
	// open: a relay that takes each new credential and then revokes it.
	revokeOnConnect bool
	registerCalls   int    // registrations asked for, refused or not
	asked           string // the last registration's body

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
		if r.noRoutes != 0 {
			w.WriteHeader(r.noRoutes)
			return
		}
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
		r.rendezvous, r.ttlSeconds = body.Hash, body.TTLSeconds
		r.opened++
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
		r.registerCalls++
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
		if r.acceptOnRegister {
			r.refuse = 0
		}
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
	status, code := r.refuse, r.refuseCode
	r.mu.Unlock()
	if status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if code != "" {
			_ = json.NewEncoder(w).Encode(map[string]map[string]string{"error": {"code": code, "message": "refused"}})
		}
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
	revoke := r.revokeOnConnect
	r.mu.Unlock()
	if old != nil {
		go old.Close(4002, "replaced")
	}
	if revoke {
		go ws.Close(4001, "this desktop is no longer registered with the relay")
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
	ch <- ws
	ch <- nil // taken
	<-ch      // closed when connect's copying ends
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
	var once sync.Once
	copyDone := func() {
		relayEnd.Close()
		host.CloseNow()
		once.Do(func() { close(ch) })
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
	// Backoff delays are not waited out.
	f.host.wait = func(ctx context.Context, _ time.Duration) bool {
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
