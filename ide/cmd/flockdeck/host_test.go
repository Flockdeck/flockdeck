package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/testiso"
)

// freshState points the host's state directory, and the home folder where
// Claude Code keeps its conversations, at a new folder.
func freshState(t *testing.T) {
	t.Helper()
	fresh := t.TempDir()
	for _, v := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "HOME", "USERPROFILE"} {
		t.Setenv(v, fresh)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(fresh, ".claude"))
}

// testHost is a host serving in this process until the test ends.
type testHost struct {
	addr, token string
}

func serveHere(t *testing.T) *testHost {
	t.Helper()
	waitForChildren(t)
	ctx, cancel := context.WithCancel(context.Background())
	r, w := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, nil, w, io.Discard) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, r) }()
	page, err := url.Parse(strings.TrimSpace(strings.TrimPrefix(line, "Flockdeck is at ")))
	if err != nil {
		t.Fatal(err)
	}
	return &testHost{addr: page.Host, token: strings.TrimPrefix(page.Fragment, proto.TokenFragment+"=")}
}

// waitForChildren makes the test wait, once the cleanups registered after it
// have run, for the processes it started to exit, before its temporary folders
// are removed. On Windows a file a process still holds open is only marked for
// deletion, so a session's process or a shell still exiting left its folder
// "not empty" when the test removed it.
func waitForChildren(t *testing.T) {
	t.Helper()
	t.TempDir() // the folders are removed after this cleanup, which runs first
	t.Cleanup(func() {
		end := time.Now().Add(15 * time.Second)
		for left := descendants(os.Getpid()); len(left) > 0; left = descendants(os.Getpid()) {
			if time.Now().After(end) {
				t.Logf("processes %v were still running when the test ended", left)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

// descendants lists the running processes started by pid or one of its own.
// It is empty where proctree.Parents knows no processes.
func descendants(pid int) []int {
	parents := proctree.Parents()
	var out []int
	for p := range parents {
		for q, depth := p, 0; depth < 64; depth++ {
			pp, ok := parents[q]
			if !ok || pp == q {
				break
			}
			if pp == pid {
				out = append(out, p)
				break
			}
			q = pp
		}
	}
	return out
}

// buildOnPath builds each Go command in srcs under the name it maps to, and
// puts the folders that hold them first on PATH.
func buildOnPath(t *testing.T, srcs map[string]string) {
	t.Helper()
	path := os.Getenv("PATH")
	for src, name := range srcs {
		path = filepath.Dir(testiso.Program(t, src, name)) + string(os.PathListSeparator) + path
	}
	t.Setenv("PATH", path)
}

// testClient is a window: it reads everything it is sent, gives stream
// credit back so that streams keep flowing, and counts the bytes.
type testClient struct {
	ws       *websocket.Conn
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	id       uint64
	waiting  map[uint64]chan proto.Response
	received atomic.Int64
	// data counts the stream frames it was sent: terminal output among them.
	data atomic.Int64
	// streams keeps what each stream sent, for a test that reads streams;
	// nil, they are only counted.
	streams map[uint32]*keptStream
}

// keptStream is what a stream sent, and whether it has ended.
type keptStream struct {
	data  []byte
	ended chan struct{}
}

// keepStreams makes c keep what every stream sends from now on.
func (c *testClient) keepStreams() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.streams = map[uint32]*keptStream{}
}

// kept is stream id's own, made on first use.
func (c *testClient) kept(id uint32) *keptStream {
	k := c.streams[id]
	if k == nil {
		k = &keptStream{ended: make(chan struct{})}
		c.streams[id] = k
	}
	return k
}

// stream waits for stream id to end and returns what it sent.
func (c *testClient) stream(t *testing.T, id uint32) []byte {
	t.Helper()
	c.mu.Lock()
	k := c.kept(id)
	c.mu.Unlock()
	select {
	case <-k.ended:
	case <-time.After(time.Minute):
		t.Fatalf("stream %d did not end", id)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return k.data
}

func (h *testHost) dial(t *testing.T) *testClient {
	t.Helper()
	c := h.dialUntilClosed(t)
	t.Cleanup(c.cancel)
	return c
}

// dialUntilClosed is dial for a window the test closes itself: a soak opens
// thousands, and a cleanup for each would be held until it ends.
func (h *testHost) dialUntilClosed(t *testing.T) *testClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ws, _, err := websocket.Dial(ctx, "ws://"+h.addr+proto.WSPath, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Origin": {"http://" + h.addr}},
		Subprotocols: []string{proto.Subprotocol, proto.TokenProtocolPrefix + h.token},
	})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	return newTestClient(t, ctx, cancel, ws)
}

// newTestClient reads ws as a window does, and says hello.
func newTestClient(t *testing.T, ctx context.Context, cancel context.CancelFunc, ws *websocket.Conn) *testClient {
	t.Helper()
	ws.SetReadLimit(proto.HeaderSize + proto.MaxControl)
	c := &testClient{ws: ws, ctx: ctx, cancel: cancel, waiting: map[uint64]chan proto.Response{}}
	go c.read()
	c.call(t, "hello", proto.HelloParams{Major: proto.Major}, nil)
	return c
}

func (c *testClient) read() {
	for {
		_, b, err := c.ws.Read(c.ctx)
		if err != nil {
			return
		}
		c.received.Add(int64(len(b)))
		f, err := proto.Decode(b)
		if err != nil {
			continue
		}
		switch f.Type {
		case proto.FrameData:
			c.data.Add(1)
			c.mu.Lock()
			if c.streams != nil {
				k := c.kept(f.Stream)
				k.data = append(k.data, f.Payload...)
			}
			c.mu.Unlock()
			w, _ := proto.Window(f.Stream, uint32(len(f.Payload))).Encode()
			_ = c.ws.Write(c.ctx, websocket.MessageBinary, w)
		case proto.FrameClose, proto.FrameReset:
			c.mu.Lock()
			if c.streams != nil {
				k := c.kept(f.Stream)
				select {
				case <-k.ended:
				default:
					close(k.ended)
				}
			}
			c.mu.Unlock()
		case proto.FrameControl:
			var r proto.Response
			if json.Unmarshal(f.Payload, &r) != nil || r.ID == 0 {
				continue
			}
			c.mu.Lock()
			ch := c.waiting[r.ID]
			delete(c.waiting, r.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- r
			}
		}
	}
}

// request sends a request, saying the client has the answer of digest have,
// and waits for its response.
func (c *testClient) request(t *testing.T, method string, params any, have string) proto.Response {
	t.Helper()
	r, err := c.send(method, params, have)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// send is request for any goroutine: what fails is returned.
func (c *testClient) send(method string, params any, have string) (proto.Response, error) {
	raw, _ := json.Marshal(params)
	ch := make(chan proto.Response, 1)
	c.mu.Lock()
	c.id++
	id := c.id
	c.waiting[id] = ch
	c.mu.Unlock()
	b, _ := json.Marshal(proto.Request{ID: id, Method: method, Params: raw, Have: have})
	f, _ := proto.Frame{Type: proto.FrameControl, Payload: b}.Encode()
	if err := c.ws.Write(c.ctx, websocket.MessageBinary, f); err != nil {
		return proto.Response{}, err
	}
	select {
	case r := <-ch:
		if r.Error != nil {
			return r, fmt.Errorf("%s: %v", method, r.Error)
		}
		return r, nil
	case <-time.After(2 * time.Minute):
		return proto.Response{}, fmt.Errorf("%s: no answer", method)
	}
}

func (c *testClient) call(t *testing.T, method string, params, result any) {
	t.Helper()
	r := c.request(t, method, params, "")
	if result != nil {
		if err := json.Unmarshal(r.Result, result); err != nil {
			t.Fatal(err)
		}
	}
}

// open opens dir as a project and returns its project folder.
func (c *testClient) open(t *testing.T, dir string) proto.CheckoutParams {
	t.Helper()
	var p proto.Project
	c.call(t, "projects.open", proto.ProjectOpenParams{Path: dir}, &p)
	return proto.CheckoutParams{ProjectID: p.ID}
}

func (c *testClient) close() {
	c.ws.Close(websocket.StatusNormalClosure, "")
	c.cancel()
}
