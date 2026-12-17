package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

type client struct {
	t    *testing.T
	send func([]byte)
	recv chan proto.Frame
	id   uint64
}

func (c *client) frame(f proto.Frame) {
	c.t.Helper()
	b, err := f.Encode()
	if err != nil {
		c.t.Fatal(err)
	}
	c.send(b)
}

func (c *client) next() proto.Frame {
	c.t.Helper()
	select {
	case f := <-c.recv:
		return f
	case <-time.After(5 * time.Second):
		c.t.Fatal("no frame")
		return proto.Frame{}
	}
}

func (c *client) request(method string, params any) uint64 {
	c.t.Helper()
	c.id++
	raw, _ := json.Marshal(params)
	b, _ := json.Marshal(proto.Request{ID: c.id, Method: method, Params: raw})
	c.frame(proto.Frame{Type: proto.FrameControl, Payload: b})
	return c.id
}

func (c *client) response() proto.Response {
	c.t.Helper()
	f := c.next()
	var r proto.Response
	if f.Type != proto.FrameControl || json.Unmarshal(f.Payload, &r) != nil {
		c.t.Fatalf("expected a response, got type %d", f.Type)
	}
	return r
}

func (c *client) call(method string, params any) proto.Response {
	c.t.Helper()
	id := c.request(method, params)
	r := c.response()
	if r.ID != id {
		c.t.Fatalf("response %d to request %d", r.ID, id)
	}
	return r
}

func (c *client) hello() {
	c.t.Helper()
	if r := c.call("hello", proto.HelloParams{Major: proto.Major}); r.Error != nil {
		c.t.Fatal(r.Error)
	}
}

type pipe struct {
	in, out chan []byte
	done    context.Context
	close   context.CancelFunc
}

func (p *pipe) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-p.in:
		return b, nil
	case <-p.done.Done():
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *pipe) Write(ctx context.Context, b []byte) error {
	select {
	case p.out <- b:
		return nil
	case <-p.done.Done():
		return io.EOF
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *pipe) Close() error { p.close(); return nil }

// connect serves a connection in memory and returns its client.
func connect(t *testing.T, s *Server, role proto.Role) (*client, <-chan struct{}) {
	t.Helper()
	p := &pipe{in: make(chan []byte), out: make(chan []byte, 1024)}
	p.done, p.close = context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = s.ServeConn(context.Background(), p, role)
	}()
	c := &client{t: t, recv: make(chan proto.Frame, 1024)}
	c.send = func(b []byte) {
		select {
		case p.in <- b:
		case <-p.done.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("the host is not reading")
		}
	}
	go func() {
		for {
			select {
			case b := <-p.out:
				f, err := proto.Decode(b)
				if err != nil {
					t.Error(err)
					return
				}
				c.recv <- f
			case <-p.done.Done():
				return
			}
		}
	}()
	t.Cleanup(func() {
		p.close()
		select {
		case <-served:
		case <-time.After(5 * time.Second):
			t.Error("the connection did not finish")
		}
	})
	return c, served
}

func TestSocketRefusesBadTokenOriginAndHost(t *testing.T) {
	s := New(Options{})
	ts := httptest.NewServer(s)
	defer ts.Close()
	addr := strings.TrimPrefix(ts.URL, "http://")
	dial := func(token, origin, host string) (*websocket.Conn, int) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		ws, resp, err := websocket.Dial(ctx, "ws://"+addr+"/ws", &websocket.DialOptions{
			Host: host, HTTPHeader: h,
			Subprotocols: []string{proto.Subprotocol, proto.TokenProtocolPrefix + token},
		})
		if err != nil {
			if resp == nil {
				t.Fatal(err)
			}
			return nil, resp.StatusCode
		}
		return ws, resp.StatusCode
	}
	good := "http://" + addr
	for name, tc := range map[string]struct {
		token, origin, host string
		want                int
	}{
		"wrong token":    {"nope", good, "", 401},
		"empty token":    {"", good, "", 401},
		"no origin":      {s.Token(), "", "", 403},
		"another origin": {s.Token(), "http://example.com", "", 403},
		"a rebound name": {s.Token(), "http://evil.example:80", "evil.example:80", 403},
		"another port":   {s.Token(), "http://127.0.0.1:1", "", 403},
	} {
		ws, code := dial(tc.token, tc.origin, tc.host)
		if ws != nil {
			ws.CloseNow()
		}
		if code != tc.want {
			t.Errorf("%s: status %d, want %d", name, code, tc.want)
		}
	}
	ws, _ := dial(s.Token(), good, "")
	if ws == nil {
		t.Fatal("the right token and origin were refused")
	}
	defer ws.CloseNow()
	if ws.Subprotocol() != proto.Subprotocol {
		t.Errorf("subprotocol %q", ws.Subprotocol())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, _ := proto.Frame{Type: proto.FrameControl, Payload: []byte(`{"id":1,"method":"hello","params":{"major":1}}`)}.Encode()
	if err := ws.Write(ctx, websocket.MessageBinary, b); err != nil {
		t.Fatal(err)
	}
	_, got, err := ws.Read(ctx)
	if err != nil || !bytes.Contains(got, []byte(`"role":"owner"`)) {
		t.Fatalf("hello: %s %v", got, err)
	}
}

func code(r proto.Response) proto.Code {
	if r.Error == nil {
		return ""
	}
	return r.Error.Code
}

func TestHelloAndErrors(t *testing.T) {
	s := New(Options{Machine: "m"})
	s.Handle("projects.list", Func(func(context.Context, *Conn, proto.Empty) (proto.ProjectList, error) {
		return proto.ProjectList{}, errors.New("secret detail")
	}))
	c, _ := connect(t, s, proto.RoleWatch)
	if got := code(c.call("projects.list", nil)); got != proto.CodeInvalid {
		t.Errorf("before hello: %q", got)
	}
	if got := code(c.call("hello", proto.HelloParams{Major: proto.Major + 1})); got != proto.CodeInvalid {
		t.Errorf("another major version: %q", got)
	}
	c.hello()
	r := c.call("projects.list", nil)
	if code(r) != proto.CodeInternal || strings.Contains(r.Error.Message+r.Error.Detail, "secret") {
		t.Errorf("a plain error reached the client: %+v", r.Error)
	}
	if got := code(c.call("files.tree", nil)); got != proto.CodeUnavailable {
		t.Errorf("unhandled: %q", got)
	}
	if got := code(c.call("no.such", nil)); got != proto.CodeInvalid {
		t.Errorf("unknown: %q", got)
	}
}

// A stream nobody consumes stops at its window and does not hold up another
// stream or other requests.
func TestASlowStreamDoesNotStallOthers(t *testing.T) {
	s := New(Options{})
	big := bytes.Repeat([]byte("x"), proto.StreamWindow+10)
	s.Handle("files.read", Func(func(ctx context.Context, c *Conn, p proto.PathParams) (proto.ReadResult, error) {
		id, err := c.Stream(ctx, func(st *Stream) error {
			_, err := st.Write(big)
			return err
		})
		return proto.ReadResult{Stream: id}, err
	}))
	c, _ := connect(t, s, proto.RoleOwner)
	c.hello()
	open := func() uint32 {
		var r proto.ReadResult
		resp := c.call("files.read", proto.PathParams{})
		if resp.Error != nil || json.Unmarshal(resp.Result, &r) != nil {
			t.Fatal(resp.Error)
		}
		return r.Stream
	}
	got := map[uint32]int{}
	until := func(id uint32, n int) {
		for got[id] < n {
			f := c.next()
			if f.Type != proto.FrameData {
				t.Fatalf("type %d", f.Type)
			}
			got[f.Stream] += len(f.Payload)
		}
	}
	slow := open()
	until(slow, proto.StreamWindow) // never acknowledged
	fast := open()
	until(fast, proto.StreamWindow)
	c.frame(proto.Window(fast, 10))
	until(fast, len(big))
	if f := c.next(); f.Type != proto.FrameClose || f.Stream != fast {
		t.Fatalf("expected the fast stream's close, got type %d stream %d", f.Type, f.Stream)
	}
	if got[slow] != proto.StreamWindow {
		t.Errorf("the slow stream sent %d", got[slow])
	}
	c.frame(proto.Frame{Type: proto.FrameReset, Stream: slow, Payload: []byte(`{}`)})
}

func TestUploadAndItsCredit(t *testing.T) {
	s := New(Options{})
	got := make(chan int, 1)
	s.Handle("files.write", Func(func(ctx context.Context, c *Conn, p proto.WriteParams) (proto.StreamResult, error) {
		id, err := c.Stream(ctx, func(st *Stream) error {
			b, err := io.ReadAll(st)
			got <- len(b)
			if err != nil {
				return err
			}
			return Errorf(proto.CodeConflict, "changed")
		})
		return proto.StreamResult{Stream: id}, err
	}))
	c, _ := connect(t, s, proto.RoleOwner)
	c.hello()
	var r proto.StreamResult
	if resp := c.call("files.write", proto.WriteParams{}); json.Unmarshal(resp.Result, &r) != nil {
		t.Fatal(resp.Error)
	}
	chunk := make([]byte, proto.MaxData)
	credit, sent := proto.StreamWindow, 0
	for sent < 6*proto.MaxData {
		for credit < len(chunk) {
			f := c.next()
			if f.Type != proto.FrameWindow {
				t.Fatalf("type %d", f.Type)
			}
			credit += int(f.Credit())
		}
		c.frame(proto.Frame{Type: proto.FrameData, Stream: r.Stream, Payload: chunk})
		credit -= len(chunk)
		sent += len(chunk)
	}
	c.frame(proto.Frame{Type: proto.FrameClose, Stream: r.Stream})
	for {
		f := c.next()
		if f.Type == proto.FrameWindow {
			continue
		}
		if f.Type != proto.FrameReset || !bytes.Contains(f.Payload, []byte("conflict")) {
			t.Fatalf("type %d %s", f.Type, f.Payload)
		}
		break
	}
	if n := <-got; n != sent {
		t.Errorf("host read %d of %d", n, sent)
	}
}

func TestDataBeyondCreditEndsTheConnection(t *testing.T) {
	s := New(Options{})
	s.Handle("files.write", Func(func(ctx context.Context, c *Conn, p proto.WriteParams) (proto.StreamResult, error) {
		id, err := c.Stream(ctx, func(st *Stream) error {
			<-st.Context().Done() // reads nothing
			return nil
		})
		return proto.StreamResult{Stream: id}, err
	}))
	c, served := connect(t, s, proto.RoleOwner)
	c.hello()
	c.call("files.write", proto.WriteParams{})
	for range proto.StreamWindow/proto.MaxData + 1 {
		c.frame(proto.Frame{Type: proto.FrameData, Stream: 1, Payload: make([]byte, proto.MaxData)})
	}
	select {
	case <-served:
	case <-time.After(5 * time.Second):
		t.Fatal("still connected")
	}
}

func TestOrderedHandlersKeepArrivalOrder(t *testing.T) {
	s := New(Options{})
	var seen strings.Builder
	s.HandleOrdered("term.input", Func(func(_ context.Context, _ *Conn, p proto.TermInputParams) (proto.Empty, error) {
		seen.WriteString(p.Data)
		return proto.Empty{}, nil
	}))
	c, _ := connect(t, s, proto.RoleOwner)
	c.hello()
	const text = "abcdefghijklmnopqrstuvwxyz"
	for _, r := range text {
		c.request("term.input", proto.TermInputParams{Data: string(r)})
	}
	for range text {
		c.response()
	}
	if seen.String() != text {
		t.Errorf("typed %q", seen.String())
	}
}

func TestBroadcastReachesGreetedConnectionsOnly(t *testing.T) {
	s := New(Options{})
	a, _ := connect(t, s, proto.RoleWatch)
	b, _ := connect(t, s, proto.RoleOwner)
	a.hello()
	b.call("projects.list", nil) // not greeted
	s.Broadcast("host.notice", proto.HostNotice{Kind: proto.NoticeOffline})
	if f := a.next(); !bytes.Contains(f.Payload, []byte(`"host.notice"`)) {
		t.Fatalf("%s", f.Payload)
	}
	select {
	case f := <-b.recv:
		t.Errorf("an ungreeted connection got %s", f.Payload)
	case <-time.After(100 * time.Millisecond):
	}
}

// A connection that names the events it reads gets only those; one that
// names none gets every event.
func TestBroadcastSendsOnlyTheEventsAConnectionWants(t *testing.T) {
	s := New(Options{})
	phone, _ := connect(t, s, proto.RoleWatch)
	desk, _ := connect(t, s, proto.RoleOwner)
	phone.hello()
	desk.hello()
	if r := phone.call("events.want", proto.EventsWantParams{Events: []string{"host.notice"}}); r.Error != nil {
		t.Fatal(r.Error)
	}
	s.Broadcast("lsp.diagnostics", proto.LSPFileDiagnostics{Path: "main.go"})
	s.Broadcast("host.notice", proto.HostNotice{Kind: proto.NoticeOffline})
	if f := phone.next(); !bytes.Contains(f.Payload, []byte(`"host.notice"`)) {
		t.Errorf("the phone got %s first", f.Payload)
	}
	for _, want := range []string{`"lsp.diagnostics"`, `"host.notice"`} {
		if f := desk.next(); !bytes.Contains(f.Payload, []byte(want)) {
			t.Errorf("the desk got %s, want %s", f.Payload, want)
		}
	}
}

// Since minor 5 a client sends its first reads behind hello without waiting
// for its answer: they are served after it, by the connection's role, so a
// Watch connection's Owner-only read is still refused.
func TestRequestsSentBehindHelloAreServedAfterIt(t *testing.T) {
	s := New(Options{})
	s.Handle("projects.list", Func(func(context.Context, *Conn, proto.Empty) (proto.ProjectList, error) { return proto.ProjectList{}, nil }))
	s.Handle("settings.get", Func(func(context.Context, *Conn, proto.Empty) (proto.Settings, error) { return proto.Settings{}, nil }))
	phone, _ := connect(t, s, proto.RoleWatch)
	hello := phone.request("hello", proto.HelloParams{Major: proto.Major})
	read := phone.request("projects.list", nil)
	owners := phone.request("settings.get", nil)
	if r := phone.response(); r.ID != hello || r.Error != nil {
		t.Fatalf("first answer %d (%v), want hello's", r.ID, r.Error)
	}
	// A refusal is answered at once, so it may overtake the read.
	for range 2 {
		r := phone.response()
		if refused := r.Error != nil; r.ID != read && r.ID != owners || refused != (r.ID == owners) {
			t.Errorf("answer %d: error %v", r.ID, r.Error)
		}
	}
}

// An event sent before the host heard that the client now reads it is held,
// and sent when the client names it, ahead of the answer and so of the
// answers to the requests after it.
func TestAnEventNamedLateIsSentAheadOfTheAnswer(t *testing.T) {
	s := New(Options{})
	s.Handle("projects.list", Func(func(context.Context, *Conn, proto.Empty) (proto.ProjectList, error) { return proto.ProjectList{}, nil }))
	phone, _ := connect(t, s, proto.RoleWatch)
	phone.hello()
	if r := phone.call("events.want", proto.EventsWantParams{Events: []string{"host.notice"}}); r.Error != nil {
		t.Fatal(r.Error)
	}
	// The client added a listener of lsp.diagnostics as this went out.
	s.Broadcast("lsp.diagnostics", proto.LSPFileDiagnostics{Path: "main.go"})
	want := phone.request("events.want", proto.EventsWantParams{Events: []string{"host.notice", "lsp.diagnostics"}})
	read := phone.request("projects.list", nil)
	if f := phone.next(); !bytes.Contains(f.Payload, []byte(`"lsp.diagnostics"`)) {
		t.Fatalf("got %s before the held event", f.Payload)
	}
	for _, id := range []uint64{want, read} {
		if r := phone.response(); r.ID != id {
			t.Fatalf("answer %d, want %d", r.ID, id)
		}
	}
	// Sent once, not again on the next events.want.
	phone.call("events.want", proto.EventsWantParams{Events: []string{"lsp.diagnostics"}})
	s.Broadcast("host.notice", proto.HostNotice{Kind: proto.NoticeOffline})
	phone.request("events.want", proto.EventsWantParams{Events: []string{"lsp.diagnostics", "host.notice"}})
	if f := phone.next(); !bytes.Contains(f.Payload, []byte(`"host.notice"`)) {
		t.Fatalf("got %s, want the held host.notice and not the diagnostics again", f.Payload)
	}
}

// An event about scratch files names them, and a diagnostic quotes their
// words, so only Owner connections get it. Every other event reaches all.
func TestAScratchEventReachesOwnersOnly(t *testing.T) {
	s := New(Options{})
	watch, _ := connect(t, s, proto.RoleWatch)
	owner, _ := connect(t, s, proto.RoleOwner)
	watch.hello()
	owner.hello()
	scratch := proto.CheckoutParams{ProjectID: "p", Checkout: proto.ScratchCheckout}
	s.Broadcast("files.changed", proto.FilesChanged{CheckoutParams: scratch, Paths: []string{"secret.md"}})
	s.Broadcast("lsp.diagnostics", proto.LSPFileDiagnostics{CheckoutParams: scratch, Path: "secret.md"})
	s.Broadcast("files.changed", proto.FilesChanged{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Paths: []string{"main.go"}})
	if f := watch.next(); bytes.Contains(f.Payload, []byte("secret.md")) || !bytes.Contains(f.Payload, []byte("main.go")) {
		t.Errorf("the Watch connection got %s first", f.Payload)
	}
	for _, want := range []string{`"files.changed"`, `"lsp.diagnostics"`, "main.go"} {
		if f := owner.next(); !bytes.Contains(f.Payload, []byte(want)) {
			t.Errorf("the Owner got %s, want %s", f.Payload, want)
		}
	}
}

// roleNotice is a notice whose detail only an Owner reads.
type roleNotice struct{ detail string }

func (n roleNotice) ForRole(r proto.Role) any {
	if r == proto.RoleOwner {
		return proto.HostNotice{Kind: proto.NoticeOffline, Message: n.detail}
	}
	return proto.HostNotice{Kind: proto.NoticeOffline}
}

// Data that says how each role reads it reaches each connection that way:
// the Owner reads the detail, a device that only watches does not.
func TestAnEventIsSentAsEachRoleReadsIt(t *testing.T) {
	s := New(Options{})
	watch, _ := connect(t, s, proto.RoleWatch)
	owner, _ := connect(t, s, proto.RoleOwner)
	watch.hello()
	owner.hello()
	s.Broadcast("host.notice", roleNotice{detail: "C:/Users/someone/secret-project"})
	if f := watch.next(); bytes.Contains(f.Payload, []byte("secret-project")) || !bytes.Contains(f.Payload, []byte(`"host.notice"`)) {
		t.Errorf("the Watch connection got %s", f.Payload)
	}
	if f := owner.next(); !bytes.Contains(f.Payload, []byte("secret-project")) {
		t.Errorf("the Owner got %s", f.Payload)
	}
}

// A handler that panics is answered with an internal error, which keeps the
// panic's text to the log, and the connection goes on answering.
func TestAPanickingHandlerIsAnsweredAndTheConnectionLives(t *testing.T) {
	s := New(Options{Machine: "m"})
	s.Handle("projects.list", Func(func(context.Context, *Conn, proto.Empty) (proto.ProjectList, error) {
		panic("secret detail")
	}))
	s.Handle("projects.closed", Func(func(context.Context, *Conn, proto.Empty) (proto.ProjectList, error) {
		return proto.ProjectList{}, nil
	}))
	c, _ := connect(t, s, proto.RoleOwner)
	c.hello()
	r := c.call("projects.list", nil)
	if code(r) != proto.CodeInternal || strings.Contains(r.Error.Message+r.Error.Detail, "secret") {
		t.Errorf("the panic was answered with %+v", r.Error)
	}
	if r := c.call("projects.closed", nil); r.Error != nil {
		t.Errorf("the next call: %+v", r.Error)
	}
}

// A handler that opens a stream and then fails never runs it, and what the
// stream held is let go: the client was never told of it.
// A narrowed stream keeps no more than a frame unanswered, however little it
// was narrowed to, and goes on as the client gives credit back.
func TestANarrowedStreamWaitsForCredit(t *testing.T) {
	s := New(Options{})
	s.Handle("files.read", Func(func(ctx context.Context, c *Conn, p proto.PathParams) (proto.ReadResult, error) {
		id, err := c.Stream(ctx, func(st *Stream) error {
			st.Narrow(1)
			_, err := st.Write(make([]byte, 3*proto.MaxData))
			return err
		})
		return proto.ReadResult{Stream: id}, err
	}))
	c, _ := connect(t, s, proto.RoleOwner)
	c.hello()
	if r := c.call("files.read", proto.PathParams{}); r.Error != nil {
		t.Fatal(r.Error)
	}
	if f := c.next(); f.Type != proto.FrameData || len(f.Payload) != proto.MaxData {
		t.Fatalf("first frame: type %d, %d bytes", f.Type, len(f.Payload))
	}
	c.frame(proto.Window(1, 10))
	if f := c.next(); f.Type != proto.FrameData || len(f.Payload) != 10 {
		t.Fatalf("after 10 bytes of credit: type %d, %d bytes", f.Type, len(f.Payload))
	}
}

func TestAStreamOfAFailedRequestIsReleased(t *testing.T) {
	s := New(Options{Machine: "m"})
	ran, released := make(chan struct{}, 1), make(chan struct{}, 1)
	s.Handle("files.read", Func(func(ctx context.Context, c *Conn, _ proto.Empty) (proto.Empty, error) {
		_, err := c.Stream(ctx, func(*Stream) error { ran <- struct{}{}; return nil }, func() { released <- struct{}{} })
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, Errorf(proto.CodeInvalid, "changed my mind")
	}))
	c, _ := connect(t, s, proto.RoleOwner)
	c.hello()
	if got := code(c.call("files.read", nil)); got != proto.CodeInvalid {
		t.Fatalf("answered %q", got)
	}
	select {
	case <-released:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream was not released")
	}
	select {
	case <-ran:
		t.Error("the stream of a failed request ran")
	default:
	}
}

// stuck is a client that reads nothing and whose Close waits, as a slow
// peer's close handshake does.
type stuck struct {
	in       chan []byte
	closing  chan struct{}
	released chan struct{}
}

func (s *stuck) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-s.in:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *stuck) Write(ctx context.Context, _ []byte) error {
	<-ctx.Done()
	return ctx.Err()
}

func (s *stuck) Close() error {
	select {
	case <-s.closing:
	default:
		close(s.closing)
	}
	<-s.released
	return nil
}

// A broadcast may be made under a caller's lock, so dropping a client that
// fell behind must not wait for its connection to close.
func TestABroadcastDoesNotWaitForAStuckClientToClose(t *testing.T) {
	s := New(Options{})
	p := &stuck{in: make(chan []byte), closing: make(chan struct{}), released: make(chan struct{})}
	defer close(p.released)
	go func() { _ = s.ServeConn(context.Background(), p, proto.RoleOwner) }()
	hello, _ := json.Marshal(proto.Request{ID: 1, Method: "hello", Params: json.RawMessage(fmt.Sprintf(`{"major":%d}`, proto.Major))})
	msg, _ := proto.Frame{Type: proto.FrameControl, Payload: hello}.Encode()
	p.in <- msg
	big := strings.Repeat("x", 512<<10)
	done := make(chan struct{})
	// Until the client is dropped: the first broadcasts may come before
	// its hello has been read.
	go func() {
		defer close(done)
		for {
			select {
			case <-p.closing:
				return
			default:
				s.Broadcast("host.notice", big)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a broadcast waited for a stuck client's connection to close, or it was never dropped")
	}
}

// A large answer carries a digest, and one the client says it holds comes back
// as "same" without the result. A small one, or one that opens a stream, is
// always sent whole.
func TestALargeAnswerTheClientHoldsIsNotSentAgain(t *testing.T) {
	s := New(Options{})
	projects := proto.ProjectList{Projects: []proto.Project{}}
	for i := range 40 {
		projects.Projects = append(projects.Projects, proto.Project{ID: strings.Repeat("p", 30) + string(rune('a'+i%26)), Name: "orchard"})
	}
	s.Handle("projects.list", Func(func(context.Context, *Conn, proto.Empty) (proto.ProjectList, error) { return projects, nil }))
	s.Handle("projects.closed", Func(func(context.Context, *Conn, proto.Empty) (proto.ProjectList, error) {
		return proto.ProjectList{Projects: projects.Projects[:1]}, nil
	}))
	s.Handle("files.read", Func(func(ctx context.Context, c *Conn, p proto.PathParams) (proto.ReadResult, error) {
		id, err := c.Stream(ctx, func(st *Stream) error { return nil })
		return proto.ReadResult{Stream: id, Version: strings.Repeat("v", proto.DigestFrom)}, err
	}))
	c, _ := connect(t, s, proto.RoleOwner)
	c.hello()
	ask := func(method, have string) proto.Response {
		t.Helper()
		c.id++
		b, _ := json.Marshal(proto.Request{ID: c.id, Method: method, Have: have})
		c.frame(proto.Frame{Type: proto.FrameControl, Payload: b})
		for {
			if f := c.next(); f.Type == proto.FrameControl {
				var r proto.Response
				if err := json.Unmarshal(f.Payload, &r); err != nil || r.Error != nil {
					t.Fatalf("%v %v", err, r.Error)
				}
				return r
			}
		}
	}

	first := ask("projects.list", "")
	if len(first.Result) < proto.DigestFrom || first.Digest != proto.Digest(first.Result) || first.Same {
		t.Fatalf("first answer: digest %q, same %v, %d bytes", first.Digest, first.Same, len(first.Result))
	}
	if again := ask("projects.list", first.Digest); !again.Same || again.Result != nil || again.Digest != first.Digest {
		t.Errorf("asked with its digest: same %v, %d bytes", again.Same, len(again.Result))
	}
	if other := ask("projects.list", "another"); other.Same || len(other.Result) == 0 {
		t.Errorf("asked with another digest: same %v", other.Same)
	}
	if small := ask("projects.closed", ""); small.Digest != "" {
		t.Errorf("a small answer has a digest")
	}
	read := ask("files.read", "")
	if read.Digest != "" || ask("files.read", proto.Digest(read.Result)).Same {
		t.Errorf("an answer that opens a stream was digested")
	}
}

// A client of an older minor version is served, and is told this host's,
// which says what the host has that an older one does not.
func TestHelloSaysTheHostsMinorVersion(t *testing.T) {
	c, _ := connect(t, New(Options{Machine: "m"}), proto.RoleOwner)
	r := c.call("hello", proto.HelloParams{Major: proto.Major, Minor: 0})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	var hello proto.HelloResult
	if err := json.Unmarshal(r.Result, &hello); err != nil {
		t.Fatal(err)
	}
	if hello.Major != proto.Major || hello.Minor != proto.Minor || hello.Minor < 1 {
		t.Errorf("hello said %+v", hello)
	}
}
