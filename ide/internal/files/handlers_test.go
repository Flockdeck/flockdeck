package files

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

type historyCall struct {
	rel string
	by  proto.HistoryAuthor
}

type fakeHistory struct {
	mu      sync.Mutex
	records []historyCall
	changed []string
	read    chan struct{}
}

func (h *fakeHistory) Record(_, rel string, by proto.HistoryAuthor) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, historyCall{rel, by})
	if len(h.records) == 3 {
		close(h.read)
	}
}

func (h *fakeHistory) RecordAll(dir string, rels []string, by proto.HistoryAuthor) {
	for _, rel := range rels {
		h.Record(dir, rel, by)
	}
}

// Latest numbers a file's versions by how many records it has had.
func (h *fakeHistory) Latest(_, rel string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, r := range h.records {
		if r.rel == rel {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func (h *fakeHistory) Changed(_ string, rels []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.changed = append(h.changed, rels...)
}

// A save and a read over a real socket, and what the history is given: the
// file before and after the save, as it is when opened, and what the watcher
// sees change.
func TestSaveAndReadOverTheSocket(t *testing.T) {
	root := t.TempDir()
	projects, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Options{})
	h := &fakeHistory{read: make(chan struct{})}
	watcher := Register(srv, projects, h)
	ts := httptest.NewServer(srv)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), &websocket.DialOptions{
		HTTPHeader:   http.Header{"Origin": {ts.URL}},
		Subprotocols: []string{proto.Subprotocol, proto.TokenProtocolPrefix + srv.Token()},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send := func(f proto.Frame) {
		b, err := f.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if err := ws.Write(ctx, websocket.MessageBinary, b); err != nil {
			t.Fatal(err)
		}
	}
	next := func() proto.Frame {
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f, err := proto.Decode(b)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	id := uint64(0)
	call := func(method string, params, result any) {
		id++
		raw, _ := json.Marshal(params)
		b, _ := json.Marshal(proto.Request{ID: id, Method: method, Params: raw})
		send(proto.Frame{Type: proto.FrameControl, Payload: b})
		var r proto.Response
		if err := json.Unmarshal(next().Payload, &r); err != nil || r.Error != nil {
			t.Fatalf("%s: %v %v", method, err, r.Error)
		}
		if err := json.Unmarshal(r.Result, result); err != nil {
			t.Fatal(err)
		}
	}
	call("hello", proto.HelloParams{Major: proto.Major}, &proto.HelloResult{})
	path := proto.PathParams{CheckoutParams: proto.CheckoutParams{ProjectID: project.ID}, Path: "a.txt"}

	var w proto.StreamResult
	call("files.write", proto.WriteParams{PathParams: path, Size: 5}, &w)
	send(proto.Frame{Type: proto.FrameData, Stream: w.Stream, Payload: []byte("hello")})
	send(proto.Frame{Type: proto.FrameClose, Stream: w.Stream})
	for {
		f := next()
		if f.Type == proto.FrameWindow {
			continue
		}
		if f.Type != proto.FrameClose {
			t.Fatalf("save ended with type %d %s", f.Type, f.Payload)
		}
		break
	}

	var r proto.ReadResult
	call("files.read", path, &r)
	if r.Size != 5 || r.Version != Version([]byte("hello")) {
		t.Fatalf("read %+v", r)
	}
	if f := next(); f.Type != proto.FrameData || string(f.Payload) != "hello" {
		t.Fatalf("type %d %q", f.Type, f.Payload)
	}
	if f := next(); f.Type != proto.FrameClose {
		t.Fatalf("type %d", f.Type)
	}
	<-h.read
	you := proto.HistoryAuthor{Kind: proto.AuthorYou}
	if want := []historyCall{{"a.txt", proto.HistoryAuthor{}}, {"a.txt", you}, {"a.txt", proto.HistoryAuthor{}}}; !slices.Equal(h.records, want) {
		t.Errorf("history kept %+v", h.records)
	}
	watcher.Watch(path.CheckoutParams, root, context.Background())
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	watcher.Poll()
	if !slices.Equal(h.changed, []string{"b.txt"}) {
		t.Errorf("history saw %v change", h.changed)
	}
}
