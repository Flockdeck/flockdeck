package tunnel

import (
	"context"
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
	maxControlText = 4 << 10
)

// ErrCredential is Run's answer when the relay no longer accepts the host's
// credential. It is not retried.
var ErrCredential = errors.New("tunnel: the relay no longer accepts this machine's credential")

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

	Devices secure.Devices
	// Routes is the whole current route set. It is called each time the set is
	// sent.
	Routes func() []Route
	// Pairing reports the open link and Pair serves a flockdeck-pair/1
	// connection, which is closed when it returns. Pair must keep reading.
	// Nil for either means pairing is never open.
	Pairing func() (expires time.Time, open bool)
	Pair    func(ctx context.Context, c *secure.Conn)

	API *api.Server

	// Context tags the context an accepted device is served with, so that
	// handlers know who is calling.
	Context func(ctx context.Context, peer secure.PublicKeys) context.Context
	// OnRefused is told why a tunnel was not accepted, for the audit log: a
	// *secure.Refusal or secure.ErrPending.
	OnRefused func(error)
	// OnGrantRefused is told of a grant method called over a tunnel.
	OnGrantRefused func(peer secure.PublicKeys, method string)

	Log    *log.Logger   // nil discards
	Timing secure.Timing // zero for the specified times
}

// Host is this machine's side of the relay.
type Host struct {
	cfg    Config
	base   *url.URL
	client *http.Client
	secure *secure.Host
	// wait is replaced by tests.
	wait func(ctx context.Context, d time.Duration) bool

	dirty  chan struct{} // the route set needs sending
	routes sync.Mutex    // one route set on the wire at a time

	mu        sync.Mutex
	connected bool
	lastErr   error
	dialling  map[string]context.CancelFunc
	tunnels   int
	work      sync.WaitGroup
}

// New loads the host's identity. Keys that are missing or cannot be read are an
// error: nothing here makes or replaces them (secure.EnsureHostIdentity does,
// on "remote enable").
func New(cfg Config) (*Host, error) {
	u, err := url.Parse(cfg.RelayURL)
	if err != nil {
		return nil, fmt.Errorf("tunnel: relay URL: %w", err)
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("tunnel: the relay URL must be a scheme and a host, and nothing else")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && api.LoopbackHost(hostPort(u))) {
		return nil, errors.New("tunnel: the relay URL must be https://")
	}
	if cfg.Credential == "" || cfg.Devices == nil || cfg.Routes == nil || cfg.API == nil {
		return nil, errors.New("tunnel: Credential, Devices, Routes and API are required")
	}
	id, err := secure.LoadHostIdentity(cfg.StateDir)
	if err != nil {
		return nil, fmt.Errorf("tunnel: remote access cannot start: %w", err)
	}
	if cfg.Log == nil {
		cfg.Log = log.New(io.Discard, "", 0)
	}
	pairing := cfg.Pairing
	if cfg.Pair == nil {
		pairing = nil
	}
	return &Host{
		cfg:  cfg,
		base: &url.URL{Scheme: u.Scheme, Host: u.Host, Path: basePath},
		// A redirect would take the credential somewhere that was not chosen.
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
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
		dirty:    make(chan struct{}, 1),
		dialling: map[string]context.CancelFunc{},
	}, nil
}

func hostPort(u *url.URL) string {
	if u.Port() != "" {
		return u.Host
	}
	return u.Host + ":80"
}

// Status reports whether the control connection is up, and if not, why the
// last one ended.
func (h *Host) Status() (connected bool, last error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connected, h.lastErr
}

func (h *Host) setStatus(connected bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.connected, h.lastErr = connected, err
}

// Run keeps the host reachable until ctx ends, which closes every remote
// connection, or the relay refuses the credential (ErrCredential). It may run
// only once at a time.
func (h *Host) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer h.work.Wait()
	defer cancel()
	h.work.Add(1)
	go func() {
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
		if !h.wait(ctx, max(backoff.Delay(), retryAfter)) {
			return nil
		}
	}
}

// control holds one control connection (section 8.2) and returns how long it
// was up.
func (h *Host) control(ctx context.Context) (up time.Duration, retryAfter time.Duration, _ error) {
	dctx, cancel := context.WithTimeout(ctx, requestTimeout)
	ws, resp, err := h.dial(dctx, "host/control")
	cancel()
	if err != nil {
		if resp == nil {
			return 0, 0, err
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return 0, 0, ErrCredential
		}
		return 0, after(resp), fmt.Errorf("tunnel: the relay answered %s", resp.Status)
	}
	defer ws.CloseNow()
	ws.SetReadLimit(maxControlText)
	started := time.Now()
	h.setStatus(true, nil)
	// After a reconnect the whole set goes again.
	h.RoutesChanged()

	cctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-cctx.Done():
				return
			case <-t.C:
			}
			pctx, cancel := context.WithTimeout(cctx, requestTimeout)
			err := ws.Ping(pctx)
			cancel()
			if err != nil {
				ws.CloseNow()
				return
			}
		}
	}()

	for {
		typ, data, err := ws.Read(cctx)
		if err != nil {
			if websocket.CloseStatus(err) == closeCredential {
				err = ErrCredential
			}
			return time.Since(started), 0, err
		}
		// routeId and pair are not read: they decide nothing here.
		var msg struct {
			Type   string `json:"type"`
			Tunnel string `json:"tunnel"`
		}
		if typ != websocket.MessageText || json.Unmarshal(data, &msg) != nil {
			return time.Since(started), 0, errors.New("tunnel: the relay sent something that is not a message")
		}
		if !validTunnelID(msg.Tunnel) {
			continue
		}
		switch msg.Type {
		case "open":
			if !h.open(ctx, msg.Tunnel) {
				reject, _ := json.Marshal(map[string]string{"type": "reject", "tunnel": msg.Tunnel})
				wctx, cancel := context.WithTimeout(cctx, requestTimeout)
				err := ws.Write(wctx, websocket.MessageText, reject)
				cancel()
				if err != nil {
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

// The id goes into a request path.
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

// open starts serving a tunnel, or reports that the host will not take it.
func (h *Host) open(ctx context.Context, id string) bool {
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
		h.serve(ctx, ws)
	}()
	return true
}

// serve runs one tunnel to its end.
func (h *Host) serve(ctx context.Context, ws *websocket.Conn) {
	// live ends the moment anything closes the connection, a revoke included.
	live, drop := context.WithCancel(ctx)
	defer drop()
	raw := newStreamConn(ws, drop)
	defer raw.Close()
	defer context.AfterFunc(ctx, func() { raw.Close() })()

	c, role, err := h.secure.Accept(ctx, raw)
	if err != nil {
		if h.cfg.OnRefused != nil && ctx.Err() == nil {
			h.cfg.OnRefused(err)
		}
		return
	}
	defer c.Close()
	if c.ALPN() == secure.ALPNPair {
		h.cfg.Pair(live, c)
		return
	}
	peer := c.Peer()
	t := &remote{conn: c, peer: peer, refused: h.cfg.OnGrantRefused}
	sctx := live
	if h.cfg.Context != nil {
		sctx = h.cfg.Context(live, peer)
	}
	err = h.cfg.API.ServeConn(sctx, t, role)
	if err != nil && live.Err() == nil && !errors.Is(err, io.EOF) {
		h.cfg.Log.Printf("tunnel: a remote connection ended: %v", err)
	}
}

// refusedInMilestone1b are the grant methods (section 6.4). No tunnel
// connection may call them, whatever its role.
var refusedInMilestone1b = map[string]bool{
	"devices.startPairing": true,
	"devices.verify":       true,
	"devices.setRole":      true,
}

// remote is an accepted connection as the API sees it.
type remote struct {
	conn    *secure.Conn
	peer    secure.PublicKeys
	refused func(secure.PublicKeys, string)
}

func (r *remote) Read(ctx context.Context) ([]byte, error) {
	for {
		msg, err := r.conn.Read(ctx)
		if err != nil {
			return nil, err
		}
		// What was buffered before a revoke is dropped.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Parsed exactly as the API parses it, so the two cannot disagree on
		// which method was called.
		f, err := proto.Decode(msg)
		if err != nil || f.Type != proto.FrameControl {
			return msg, nil
		}
		var req proto.Request
		if json.Unmarshal(f.Payload, &req) != nil || req.ID == 0 || !refusedInMilestone1b[req.Method] {
			return msg, nil
		}
		if r.refused != nil {
			r.refused(r.peer, req.Method)
		}
		body, err := json.Marshal(proto.Response{ID: req.ID, Error: api.Errorf(proto.CodeForbidden, "do this at the machine, with the flockdeck remote command")})
		if err != nil {
			return nil, err
		}
		out, err := proto.Frame{Type: proto.FrameControl, Payload: body}.Encode()
		if err != nil {
			return nil, err
		}
		if err := r.Write(ctx, out); err != nil {
			return nil, err
		}
	}
}

func (r *remote) Write(ctx context.Context, msg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.conn.Write(ctx, msg)
}

func (r *remote) Close() error { return r.conn.Close() }
