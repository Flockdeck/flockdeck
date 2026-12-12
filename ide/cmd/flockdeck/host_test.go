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
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/proto"
)

// freshState points the host's state directory at a new folder.
func freshState(t *testing.T) {
	t.Helper()
	fresh := t.TempDir()
	for _, v := range []string{"APPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(v, fresh)
	}
}

// testHost is a host serving in this process until the test ends.
type testHost struct {
	addr, token string
}

func serveHere(t *testing.T) *testHost {
	t.Helper()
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

// buildOnPath builds each Go command in srcs under the name it maps to, in a
// folder put first on PATH.
func buildOnPath(t *testing.T, srcs map[string]string) {
	t.Helper()
	bin := t.TempDir()
	for src, name := range srcs {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, name), src).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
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
}

func (h *testHost) dial(t *testing.T) *testClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ws, _, err := websocket.Dial(ctx, "ws://"+h.addr+proto.WSPath, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Origin": {"http://" + h.addr}},
		Subprotocols: []string{proto.Subprotocol, proto.TokenProtocolPrefix + h.token},
	})
	if err != nil {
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
			w, _ := proto.Window(f.Stream, uint32(len(f.Payload))).Encode()
			_ = c.ws.Write(c.ctx, websocket.MessageBinary, w)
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
