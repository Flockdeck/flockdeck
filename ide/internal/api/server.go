// Package api serves package proto: it accepts the local WebSocket, checks the
// token and origin, dispatches methods to the handlers the other host packages
// register, and carries the byte streams with their flow control.
package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Handler answers one method. A returned *proto.Error reaches the client as it
// is; any other error is logged and reaches it as "internal".
type Handler func(ctx context.Context, c *Conn, params json.RawMessage) (any, error)

// Func makes a Handler from a function of the method's params and result.
func Func[P, R any](f func(context.Context, *Conn, P) (R, error)) Handler {
	return func(ctx context.Context, c *Conn, raw json.RawMessage) (any, error) {
		var p P
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, Errorf(proto.CodeInvalid, "bad params")
			}
		}
		return f(ctx, c, p)
	}
}

// Errorf is a coded error for the client. Its text must not hold tokens, keys
// or file contents. An error among args is said as Plain says it.
func Errorf(code proto.Code, format string, args ...any) *proto.Error {
	said := make([]any, len(args))
	for i, a := range args {
		if err, ok := a.(error); ok {
			a = Plain(err)
		}
		said[i] = a
	}
	return &proto.Error{Code: code, Message: fmt.Sprintf(format, said...)}
}

// Options configures a Server.
type Options struct {
	Version string
	Machine string
	Log     *log.Logger // nil discards
	// Token is kept from the host before a restart. Empty makes a fresh one.
	Token string
	// OnForbidden is told of a method refused for the connection's role.
	OnForbidden func(role proto.Role, method string)
}

type route struct {
	h       Handler
	ordered bool
}

// Server holds the handlers and the open connections.
type Server struct {
	opts    Options
	token   string
	methods map[string]proto.Method

	mu     sync.Mutex
	routes map[string]route
	conns  map[*Conn]struct{}
	// present is closed while a connection is open. With none it is open,
	// and the next connection closes it.
	present chan struct{}
	// Bytes reserved by every connection, and by those that only watch.
	held, heldWatch int64
	// earlier is the large answers sent on any connection, by role, method,
	// params and digest, so that a client is sent a patch to the one it
	// holds, from this connection or one before it.
	earlier sentAnswers
}

// New returns a server with a fresh token.
func New(opts Options) *Server {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	if opts.Log == nil {
		opts.Log = log.New(io.Discard, "", 0)
	}
	s := &Server{
		opts:    opts,
		token:   cmp.Or(opts.Token, hex.EncodeToString(b[:])),
		methods: make(map[string]proto.Method, len(proto.Methods)),
		routes:  map[string]route{},
		conns:   map[*Conn]struct{}{},
		present: make(chan struct{}),
	}
	for _, m := range proto.Methods {
		s.methods[m.Name] = m
	}
	return s
}

// Connected is closed while a connection is open: a loop whose only work is
// to tell windows waits on it rather than looking with none to tell.
func (s *Server) Connected() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.present
}

// Token is what a local client must present. It lasts as long as the server.
func (s *Server) Token() string { return s.token }

// Handle registers the handler of a method named in proto.Methods. Handlers run
// concurrently.
func (s *Server) Handle(method string, h Handler) { s.handle(method, route{h: h}) }

// HandleOrdered registers a handler that runs in the order its requests arrived
// on the connection, one at a time, with the other ordered methods. Typing into
// a terminal needs this. Such a handler must be quick.
func (s *Server) HandleOrdered(method string, h Handler) {
	s.handle(method, route{h: h, ordered: true})
}

func (s *Server) handle(method string, r route) {
	if _, ok := s.methods[method]; !ok || method == "hello" {
		panic("api: no such method to handle: " + method)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.routes[method]; ok {
		panic("api: handled twice: " + method)
	}
	s.routes[method] = r
}

// ownersOnly is event data only Owner connections may see. An event that
// carries proto.CheckoutParams has it, and names the scratch files with it.
type ownersOnly interface{ OwnersOnly() bool }

// perRole is event data each role reads its own way: an Owner reads more.
type perRole interface{ ForRole(proto.Role) any }

// Broadcast sends an event to every connection that has said hello, or for
// data that is ownersOnly, to every Owner connection that has. Data that is
// perRole is sent to each connection as its role reads it.
func (s *Server) Broadcast(event string, data any) {
	owners := false
	if o, ok := data.(ownersOnly); ok {
		owners = o.OwnersOnly()
	}
	msgs := map[proto.Role][]byte{}
	msgFor := func(r proto.Role) []byte {
		if m, ok := msgs[r]; ok {
			return m
		}
		d := data
		if p, ok := data.(perRole); ok {
			d = p.ForRole(r)
		}
		var msg []byte
		if raw, err := json.Marshal(d); err != nil {
			s.opts.Log.Printf("api: event %s: %v", event, err)
		} else {
			msg, _ = json.Marshal(proto.Notification{Event: event, Data: raw})
		}
		msgs[r] = msg
		return msg
	}
	s.mu.Lock()
	conns := make([]*Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		if c.greeted.Load() && (!owners || c.Role() == proto.RoleOwner) {
			if msg := msgFor(c.Role()); msg != nil {
				c.event(event, msg)
			}
		}
	}
}

// LoopbackHost reports whether a Host header names this computer. A page of
// another site that resolves to 127.0.0.1 sends its own name instead.
func LoopbackHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// RequireLoopback refuses requests addressed to any other name.
func RequireLoopback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !LoopbackHost(r.Host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ServeHTTP is the local socket. The Origin must be the host's own page and the
// Host must be a loopback address, so no other site can reach it, even by
// pointing its name at 127.0.0.1.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !LoopbackHost(r.Host) || r.Header.Get("Origin") != "http://"+r.Host {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !s.hasToken(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{proto.Subprotocol}})
	if err != nil {
		return
	}
	ws.SetReadLimit(proto.HeaderSize + proto.MaxControl)
	_ = s.ServeConn(r.Context(), &socket{ws}, proto.RoleOwner)
}

func (s *Server) hasToken(r *http.Request) bool {
	for _, header := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, p := range strings.Split(header, ",") {
			t, ok := strings.CutPrefix(strings.TrimSpace(p), proto.TokenProtocolPrefix)
			if ok && subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1 {
				return true
			}
		}
	}
	return false
}

// Transport carries whole messages. Close must unblock a pending Read or Write.
type Transport interface {
	Read(ctx context.Context) ([]byte, error)
	Write(ctx context.Context, msg []byte) error
	Close() error
}

type socket struct{ ws *websocket.Conn }

func (s *socket) Read(ctx context.Context) ([]byte, error) {
	typ, b, err := s.ws.Read(ctx)
	if err == nil && typ != websocket.MessageBinary {
		err = errors.New("api: text message")
	}
	return b, err
}

func (s *socket) Write(ctx context.Context, msg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return s.ws.Write(ctx, websocket.MessageBinary, msg)
}

func (s *socket) Close() error { return s.ws.CloseNow() }
