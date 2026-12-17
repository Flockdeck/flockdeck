package tunnel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

const (
	basePath = "/api/ide/v1/"

	closeCredential websocket.StatusCode = 4001

	// maxTunnels bounds what the relay can make the host hold at once. The
	// relay's own limit for one host is 32.
	maxTunnels = 40
	// dialTimeout is the host's time to dial a tunnel (section 8.2).
	dialTimeout    = 10 * time.Second
	requestTimeout = 15 * time.Second
	pingEvery      = 30 * time.Second
	// retryEvery is how often Retry may end a wait.
	retryEvery     = 10 * time.Second
	maxControlText = 4 << 10
)

// ErrCredential is Run's answer when the relay no longer accepts the host's
// credential. It is not retried.
var ErrCredential = errors.New("the relay no longer accepts this machine's credential")

// errRestarting is a connection the relay ended, or refused, because it is
// restarting: it is tried again soon, without the usual backoff.
var errRestarting = errors.New("the relay is restarting")

// Route is one device's permission to reach this host through the relay
// (section 8.4). Hash is base64url, without padding, of the SHA-384 of the
// route token's 32 bytes.
type Route struct {
	ID   string `json:"routeId"`
	Hash string `json:"hash"`
}

// Config is what a Host needs. RelayURL, Credential, StateDir, Devices, Routes
// and API are required.
type Config struct {
	// RelayURL is https://host[:port]. Plain http is for a loopback address.
	RelayURL   string
	Credential string // the host credential from registration
	StateDir   string // holds identity/, which must already exist
	Devices    secure.Devices
	// Routes is the whole current route set. It is called each time the set is
	// sent.
	Routes func() []Route
	// Pairing reports the open link and Pair serves a flockdeck-pair/1
	// connection, which is closed when it returns. Pair must keep reading.
	// Nil for either means pairing is never open.
	Pairing func() (expires time.Time, open bool)
	Pair    func(ctx context.Context, c *secure.Conn)
	// Rendezvous reports the open link's rendezvous, which is opened again on
	// every control connection, since a relay that restarted has forgotten it.
	// Nil means none is.
	Rendezvous func() (hash string, expires time.Time, open bool)
	// EmailPairing reports whether this machine takes devices paired by
	// email, which the relay is told on every control connection and after
	// EmailPairingChanged. EmailPair serves a flockdeck-pair/1 connection from
	// a device whose key the relay stated, and must check the setting itself.
	// Nil for EmailPair means none is ever taken.
	EmailPairing func() bool
	EmailPair    func(ctx context.Context, c *secure.Conn)

	API *api.Server

	// Context tags the context an accepted device is served with, so that
	// handlers know who is calling.
	Context func(ctx context.Context, peer secure.PublicKeys) context.Context
	// OnRefused is told why a tunnel was not accepted, for the audit log: a
	// *secure.Refusal or secure.ErrPending.
	OnRefused func(error)

	Log    *log.Logger   // nil discards
	Timing secure.Timing // zero for the specified times
}

// Host is this machine's side of the relay.
type Host struct {
	cfg    Config
	base   *url.URL
	client *http.Client
	secure *secure.Host
	// wait and now are replaced by tests.
	wait func(ctx context.Context, d time.Duration) bool
	now  func() time.Time

	dirty  chan struct{} // the route set needs sending
	retry  chan struct{} // dial the relay again without waiting out the backoff
	email  chan struct{} // the email pairing setting needs sending
	routes sync.Mutex    // one route set on the wire at a time
	// rendezvous puts one rendezvous call on the wire at a time, so that one
	// opened again on connecting never replaces a newer link's.
	rendezvous sync.Mutex

	mu        sync.Mutex
	connected bool
	worked    bool // the credential opened a control connection at least once
	lastErr   error
	unrouted  error // the relay's refusal of the last route set, nil once it took one
	dialling  map[string]context.CancelFunc
	tunnels   int
	waiting   bool      // a wait that Retry may end
	retried   time.Time // when Retry last ended one
	work      sync.WaitGroup
}

// apiBase checks a relay URL and returns where its API is.
func apiBase(relay string) (*url.URL, error) {
	u, err := url.Parse(relay)
	if err != nil {
		return nil, fmt.Errorf("relay URL: %w", err)
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("the relay URL must look like https://relay.example.com, with no path")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && api.LoopbackHost(hostPort(u))) {
		return nil, errors.New("the relay URL must be https://")
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: basePath}, nil
}

// New loads the host's identity. Keys that are missing or cannot be read are an
// error: nothing here makes or replaces them (secure.EnsureHostIdentity does,
// on "remote enable").
func New(cfg Config) (*Host, error) {
	base, err := apiBase(cfg.RelayURL)
	if err != nil {
		return nil, err
	}
	if cfg.Credential == "" || cfg.Devices == nil || cfg.Routes == nil || cfg.API == nil {
		return nil, errors.New("Credential, Devices, Routes and API are required")
	}
	id, err := secure.LoadHostIdentity(cfg.StateDir)
	if err != nil {
		return nil, fmt.Errorf("remote access cannot start: %w", err)
	}
	if cfg.Log == nil {
		cfg.Log = log.New(io.Discard, "", 0)
	}
	pairing := cfg.Pairing
	if cfg.Pair == nil {
		pairing = nil
	}
	return &Host{
		cfg:    cfg,
		base:   base,
		client: noRedirect,
		secure: &secure.Host{Identity: id, Devices: cfg.Devices, Pairing: pairing, Timing: cfg.Timing},
		wait: func(ctx context.Context, d time.Duration) bool {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return true
			case <-ctx.Done():
				return false
			}
		},
		now:      time.Now,
		dirty:    make(chan struct{}, 1),
		retry:    make(chan struct{}, 1),
		email:    make(chan struct{}, 1),
		dialling: map[string]context.CancelFunc{},
	}, nil
}

func hostPort(u *url.URL) string {
	if u.Port() != "" {
		return u.Host
	}
	return u.Host + ":80"
}

// Status reports whether devices can reach this machine through the relay,
// and if not, why: the last control connection ended, or the relay took none
// of its routes. A control connection up while the relay refused the routes
// was shown as connected, with no device able to get through.
func (h *Host) Status() (connected bool, last error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.connected && h.unrouted != nil {
		return false, h.unrouted
	}
	return h.connected, h.lastErr
}

// routed records how the last route set went: err is the relay's refusal,
// nil once it took one.
func (h *Host) routed(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.unrouted = nil
	if err != nil {
		h.unrouted = fmt.Errorf("the relay has not taken this machine's address, so no device can reach it: %w", err)
	}
}

func (h *Host) setStatus(connected bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.connected, h.lastErr = connected, err
	h.worked = h.worked || connected
}

// refusedAfterWorking reports whether the relay refused the credential after
// it had opened a connection: the relay revoked it, rather than never taking
// it.
func (h *Host) refusedAfterWorking() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.worked && errors.Is(h.lastErr, ErrCredential)
}

// Run keeps the host reachable until ctx ends, which closes every remote
// connection, or the relay refuses the credential (ErrCredential). It may run
// only once at a time. A panic ends it with an error in its Status, which the
// window shows, rather than leave remote access off without a word.
func (h *Host) Run(ctx context.Context) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = guard.Recovered("the relay host", p)
			h.setStatus(false, err)
		}
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer h.work.Wait()
	defer cancel()
	h.work.Add(1)
	go func() {
		defer guard.Recover("sending routes to the relay")
		defer h.work.Done()
		h.sendRoutes(ctx)
	}()

	var backoff secure.Backoff
	for {
		up, retryAfter, err := h.control(ctx)
		h.setStatus(false, err)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrCredential) {
			h.cfg.Log.Print(err)
			return err
		}
		h.cfg.Log.Printf("tunnel: the relay connection ended: %v", err)
		backoff.Ended(up)
		if errors.Is(err, errRestarting) {
			backoff.Restarting()
		}
		if !h.pause(ctx, max(backoff.Delay(), retryAfter), retryAfter) {
			return nil
		}
	}
}

// Retry ends the wait before the next dial, at most once in retryEvery. It
// does nothing during a dial, while connected, or while the relay's Retry-After
// has not passed.
func (h *Host) Retry() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.waiting || h.now().Sub(h.retried) < retryEvery {
		return
	}
	h.waiting, h.retried = false, h.now()
	h.retry <- struct{}{}
}

// pause waits d, of which the first floor is what the relay asked for and
// Retry cannot cut. It is false once ctx has ended.
func (h *Host) pause(ctx context.Context, d, floor time.Duration) bool {
	if floor > 0 {
		if !h.wait(ctx, floor) {
			return false
		}
		if d -= floor; d <= 0 {
			return true
		}
	}
	wctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer guard.Recover("waiting to reconnect to the relay")
		defer close(done)
		select {
		case <-h.retry:
			cancel()
		case <-wctx.Done():
		}
	}()
	h.setWaiting(true)
	waited := h.wait(wctx, d)
	h.setWaiting(false)
	cut := !waited && ctx.Err() == nil
	cancel()
	<-done
	// One that came as the wait ran out must not cut the next.
	select {
	case <-h.retry:
	default:
	}
	return waited || cut
}

func (h *Host) setWaiting(w bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waiting = w
}

// control holds one control connection (section 8.2) and returns how long it
// was up.
func (h *Host) control(ctx context.Context) (up time.Duration, retryAfter time.Duration, _ error) {
	ws, retryAfter, err := h.dialControl(ctx)
	if err != nil {
		return 0, retryAfter, err
	}
	defer ws.CloseNow()
	ws.SetReadLimit(maxControlText)
	started := time.Now()
	h.setStatus(true, nil)
	// After a reconnect the whole set goes again.
	h.RoutesChanged()

	cctx, stop := context.WithCancel(ctx)
	defer stop()
	go ping(cctx, ws)
	if h.cfg.EmailPair != nil {
		h.EmailPairingChanged()
		go h.sendEmailPairing(cctx, ws)
	}
	go h.reopenRendezvous(cctx)

	for {
		typ, data, err := ws.Read(cctx)
		if err != nil {
			switch websocket.CloseStatus(err) {
			case closeCredential:
				err = ErrCredential
			case websocket.StatusGoingAway:
				err = errRestarting
			}
			return time.Since(started), 0, err
		}
		msg, err := readControl(typ, data)
		if err != nil {
			return time.Since(started), 0, err
		}
		if msg.Tunnel == "" {
			continue
		}
		switch msg.Type {
		case "open":
			// A machine with the setting off never dials one, whatever the
			// relay last heard.
			emailOff := h.cfg.EmailPair == nil || (h.cfg.EmailPairing != nil && !h.cfg.EmailPairing())
			if (msg.EmailPair && (msg.Stated == nil || emailOff)) || !h.open(ctx, msg.Tunnel, msg.Stated) {
				if err := reject(cctx, ws, msg.Tunnel); err != nil {
					return time.Since(started), 0, err
				}
			}
		case "closed":
			h.mu.Lock()
			if cancel := h.dialling[msg.Tunnel]; cancel != nil {
				cancel()
			}
			h.mu.Unlock()
		}
	}
}

// dialControl opens the control connection. A failure says what Settings
// shows, with how long the relay asked to wait, if it did.
func (h *Host) dialControl(ctx context.Context) (_ *websocket.Conn, retryAfter time.Duration, _ error) {
	dctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	ws, resp, err := h.dial(dctx, "host/control")
	if err == nil {
		return ws, 0, nil
	}
	if resp == nil {
		// Settings shows what is returned, so Go's account of the dial goes
		// to the log only.
		if ctx.Err() == nil {
			h.cfg.Log.Printf("tunnel: dialling the relay: %v", err)
		}
		return nil, 0, errors.New("the relay could not be reached")
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, 0, ErrCredential
	case resp.StatusCode == http.StatusServiceUnavailable && relayCode(resp) == "restarting":
		return nil, 0, errRestarting
	}
	return nil, retryAfterOf(resp), fmt.Errorf("the relay answered %s", resp.Status)
}

// ping pings ws every pingEvery until ctx ends, and closes it when a pong is
// late.
func ping(ctx context.Context, ws *websocket.Conn) {
	defer guard.Recover("pinging the relay")
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		pctx, cancel := context.WithTimeout(ctx, requestTimeout)
		err := ws.Ping(pctx)
		cancel()
		if err != nil {
			ws.CloseNow()
			return
		}
	}
}

// reject tells the relay over ws that the tunnel it asked for is not taken.
func reject(ctx context.Context, ws *websocket.Conn, tunnel string) error {
	msg, _ := json.Marshal(map[string]string{"type": "reject", "tunnel": tunnel})
	wctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return ws.Write(wctx, websocket.MessageText, msg)
}

// The id goes into a request path.
// control is a message on the relay's control connection.
type control struct {
	Type   string
	Tunnel string // a valid tunnel id, or "" when the message named none
	// EmailPair is that the tunnel is a pairing by email, and Stated the key
	// the relay stated for it, nil when it stated none that is a key.
	EmailPair bool
	Stated    *secure.Fingerprint
}

// readControl reads one message of the relay's control connection. routeId
// and pair are not read: they decide nothing here. A stated key decides only
// which key a pairing by email may have.
func readControl(typ websocket.MessageType, data []byte) (control, error) {
	var msg struct {
		Type      string `json:"type"`
		Tunnel    string `json:"tunnel"`
		EmailPair *struct {
			Fingerprint string `json:"fingerprint"`
		} `json:"emailPair"`
	}
	if typ != websocket.MessageText || json.Unmarshal(data, &msg) != nil {
		return control{}, errors.New("the relay sent something that is not a message")
	}
	c := control{Type: msg.Type, EmailPair: msg.EmailPair != nil}
	if validTunnelID(msg.Tunnel) {
		c.Tunnel = msg.Tunnel
	}
	if msg.EmailPair != nil {
		c.Stated = statedKey(msg.EmailPair.Fingerprint)
	}
	return c, nil
}

func validTunnelID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

func (h *Host) dial(ctx context.Context, path string) (*websocket.Conn, *http.Response, error) {
	return websocket.Dial(ctx, h.base.String()+path, &websocket.DialOptions{
		HTTPClient:      h.client,
		HTTPHeader:      http.Header{"Authorization": {"Bearer " + h.cfg.Credential}},
		CompressionMode: websocket.CompressionDisabled, // section 4.1
	})
}

// EmailPairingChanged has the setting sent to the relay again.
func (h *Host) EmailPairingChanged() {
	select {
	case h.email <- struct{}{}:
	default:
	}
}

// sendEmailPairing tells the relay over ws whether this machine takes
// devices paired by email, each time it is asked to, until ctx ends.
func (h *Host) sendEmailPairing(ctx context.Context, ws *websocket.Conn) {
	defer guard.Recover("sending a pairing email")
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.email:
		}
		on := h.cfg.EmailPairing != nil && h.cfg.EmailPairing()
		msg, _ := json.Marshal(map[string]any{"type": "emailPairing", "on": on})
		wctx, cancel := context.WithTimeout(ctx, requestTimeout)
		err := ws.Write(wctx, websocket.MessageText, msg)
		cancel()
		if err != nil {
			// The relay may hold the old setting: the control ends, and the
			// next one sends it on connecting.
			_ = ws.Close(websocket.StatusGoingAway, "the email pairing setting could not be sent")
			return
		}
	}
}

// statedKey decodes the fingerprint a relay stated, or is nil.
func statedKey(s string) *secure.Fingerprint {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != secure.FingerprintSize {
		return nil
	}
	var f secure.Fingerprint
	copy(f[:], b)
	return &f
}

// open starts serving a tunnel, or reports that the host will not take it.
// stated is the key the relay stated for a pairing by email, or nil.
func (h *Host) open(ctx context.Context, id string, stated *secure.Fingerprint) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tunnels >= maxTunnels || h.dialling[id] != nil {
		return false
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	h.tunnels++
	h.dialling[id] = cancel
	h.work.Add(1)
	go func() {
		defer guard.Recover("a tunnel")
		defer h.work.Done()
		defer func() {
			h.mu.Lock()
			h.tunnels--
			h.mu.Unlock()
		}()
		ws, _, err := h.dial(dctx, "host/tunnels/"+id)
		h.mu.Lock()
		delete(h.dialling, id)
		h.mu.Unlock()
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				h.cfg.Log.Printf("tunnel: dialling a tunnel: %v", err)
			}
			return
		}
		h.serve(ctx, ws, stated)
	}()
	return true
}

// serve runs one tunnel to its end.
func (h *Host) serve(ctx context.Context, ws *websocket.Conn, stated *secure.Fingerprint) {
	// live ends the moment anything closes the connection, a revoke included.
	live, drop := context.WithCancel(ctx)
	defer drop()
	raw := newStreamConn(ws, drop)
	defer raw.Close()
	defer context.AfterFunc(ctx, func() { raw.Close() })()

	var c *secure.Conn
	var role proto.Role
	var err error
	if stated != nil {
		c, err = h.secure.AcceptStated(ctx, raw, *stated)
	} else {
		c, role, err = h.secure.Accept(ctx, raw)
	}
	if err != nil {
		if h.cfg.OnRefused != nil && ctx.Err() == nil {
			h.cfg.OnRefused(err)
		}
		return
	}
	defer c.Close()
	if stated != nil {
		h.cfg.EmailPair(live, c)
		return
	}
	if c.ALPN() == secure.ALPNPair {
		h.cfg.Pair(live, c)
		return
	}
	peer := c.Peer()
	t := &apiConn{conn: c}
	sctx := live
	if h.cfg.Context != nil {
		sctx = h.cfg.Context(live, peer)
	}
	err = h.cfg.API.ServeConn(sctx, t, role)
	if err != nil && live.Err() == nil && !errors.Is(err, io.EOF) {
		h.cfg.Log.Printf("tunnel: a remote connection ended: %v", err)
	}
}

// writeLimit bounds one message to a device that has stopped reading.
const writeLimit = 30 * time.Second

// apiConn is an accepted connection as the API sees it.
type apiConn struct {
	conn *secure.Conn
}

// Remote says the connection is a remote device's.
func (r *apiConn) Remote() bool { return true }

func (r *apiConn) Read(ctx context.Context) ([]byte, error) {
	msg, err := r.conn.Read(ctx)
	if err != nil {
		return nil, err
	}
	// What was buffered before a revoke is dropped.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return msg, nil
}

func (r *apiConn) Write(ctx context.Context, msg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, writeLimit)
	defer cancel()
	return r.conn.Write(ctx, msg)
}

func (r *apiConn) WriteAll(ctx context.Context, msgs [][]byte) error {
	ctx, cancel := context.WithTimeout(ctx, writeLimit)
	defer cancel()
	return r.conn.WriteAll(ctx, msgs)
}

func (r *apiConn) Close() error { return r.conn.Close() }
