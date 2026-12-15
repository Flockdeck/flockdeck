package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The host under churn: windows and remote devices come and go while sessions
// start and end, shells open and close and files change across a folder of
// several repositories. What each round held has to go with it: goroutines,
// heap, terminals and sessions. The first round starts what the host keeps for
// later ones, and the rounds after it are measured against it.
//
// HOST_SCALE=1 runs 3 rounds of 30 sessions; otherwise 2 rounds of 8, which
// find the same leaks in the time a test run has.
func TestTheHostLetsGoOfWhatChurnLeaves(t *testing.T) {
	if testing.Short() {
		t.Skip("starts sessions in rounds")
	}
	sessions, rounds := 8, 2
	if os.Getenv("HOST_SCALE") == "1" {
		sessions, rounds = 30, 3
	}
	buildOnPath(t, map[string]string{"./testdata/chattyclaude": "claude"})
	t.Setenv("CHATTY_EVERY", "20ms")
	(startupState{projects: 4, multi: 2, files: 20}).seed(t)
	remote := remoteDevices(t)
	h := serveHere(t)
	first := h.dial(t)
	var list proto.ProjectList
	first.call(t, "projects.list", proto.Empty{}, &list)
	var checkouts []proto.CheckoutParams
	var repos []string
	for _, p := range list.Projects {
		var rs proto.RepoList
		first.call(t, "vcs.repos", proto.ProjectParams{ProjectID: p.ID}, &rs)
		for _, r := range rs.Repos {
			checkouts = append(checkouts, proto.CheckoutParams{ProjectID: p.ID, Repo: r.Path})
			repos = append(repos, filepath.Join(p.Root, filepath.FromSlash(r.Path)))
		}
	}
	first.close()

	round := func(n int) {
		var clients []*testClient
		for range 3 {
			clients = append(clients, h.dial(t))
		}
		clients = append(clients, remote.dial(t, proto.RoleOwner), remote.dial(t, proto.RoleWatch))
		owner := clients[0]
		for _, c := range clients {
			for _, at := range checkouts {
				allowed(t, c, "files.watch", at)
				allowed(t, c, "files.tree", proto.PathParams{CheckoutParams: at})
			}
		}
		var started []proto.Session
		for i := range sessions {
			var s proto.Session
			at := checkouts[i%len(checkouts)]
			owner.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: at, Cols: 120, Rows: 40, StartAnyway: true}, &s)
			started = append(started, s)
		}
		var shells []string
		for i := range 5 {
			var term proto.Terminal
			owner.call(t, "term.open", proto.TermOpenParams{CheckoutParams: checkouts[i%len(checkouts)], Cols: 120, Rows: 40}, &term)
			owner.call(t, "term.input", proto.TermInputParams{ID: term.ID, Data: "echo hello\r"}, nil)
			shells = append(shells, term.ID)
		}
		for _, c := range clients {
			for _, s := range started {
				allowed(t, c, "term.attach", proto.IDParams{ID: s.TermID})
			}
			for _, id := range shells {
				allowed(t, c, "term.attach", proto.IDParams{ID: id})
			}
		}
		// Files change in every repository while the watchers poll.
		for i, dir := range repos {
			mustWrite(t, filepath.Join(dir, fmt.Sprintf("round%d-%d.txt", n, i)), "changed")
		}
		time.Sleep(3 * time.Second)
		t.Logf("round %d at its peak, %d sessions, 5 shells, 5 clients: %s", n+1, sessions, snapshot())
		for i, dir := range repos {
			_ = os.Remove(filepath.Join(dir, fmt.Sprintf("round%d-%d.txt", n, i)))
		}
		for _, s := range started {
			owner.call(t, "sessions.end", proto.IDParams{ID: s.ID}, nil)
		}
		for _, id := range shells {
			owner.call(t, "term.close", proto.IDParams{ID: id}, nil)
		}
		// Half the clients close; the rest drop without a close, as a
		// window whose computer slept or a phone out of signal does.
		for i, c := range clients {
			if i%2 == 0 {
				c.close()
			} else {
				_ = c.ws.CloseNow()
				c.cancel()
			}
		}
	}

	round(0)
	base := settledHost(t, 0)
	t.Logf("after the first round of %d sessions: %s", sessions, base)
	for n := 1; n < rounds; n++ {
		round(n)
		after := settledHost(t, base.goroutines)
		t.Logf("after round %d: %s", n+1, after)
		if after.goroutines > base.goroutines {
			_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
			t.Fatalf("round %d left %d goroutines running, %d after the first", n+1, after.goroutines-base.goroutines, base.goroutines)
		}
		if grew := int64(after.heap) - int64(base.heap); grew > 4<<20 {
			t.Errorf("round %d left the heap %d KB larger than the first did", n+1, grew>>10)
		}
	}
	c := h.dial(t)
	defer c.close()
	var left proto.SessionList
	c.call(t, "sessions.list", proto.Empty{}, &left)
	if len(left.Sessions) != 0 {
		t.Errorf("%d sessions listed after every one ended", len(left.Sessions))
	}
	for _, p := range list.Projects {
		var shells proto.TermList
		c.call(t, "term.list", proto.ProjectParams{ProjectID: p.ID}, &shells)
		if len(shells.Terminals) != 0 {
			t.Errorf("%d shells listed in %s after every one closed", len(shells.Terminals), p.Name)
		}
	}
}

// allowed calls method as c, failing the test on any error but the refusal a
// device that may only watch is given.
func allowed(t *testing.T, c *testClient, method string, params any) {
	t.Helper()
	r, err := c.send(method, params, "")
	if err != nil && (r.Error == nil || r.Error.Code != proto.CodeForbidden) {
		t.Fatal(err)
	}
}

// settledHost waits up to 20 seconds for the goroutines to come down to
// want, 0 being whatever they settle at, and measures the host. A measure
// taken as the history sweep starts counts the sweep's git, so it waits on.
func settledHost(t *testing.T, want int) hostState {
	t.Helper()
	last, still := runtime.NumGoroutine(), 0
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		n := runtime.NumGoroutine()
		if want > 0 && n <= want {
			if s := snapshot(); s.goroutines <= want {
				return s
			}
			continue
		}
		// Settled: the same count for two seconds.
		if want == 0 {
			if n == last {
				if still++; still >= 20 {
					break
				}
			} else {
				last, still = n, 0
			}
		}
	}
	return snapshot()
}

// remoteServer serves connections on the host's API with a role, as the tunnel
// serves a paired device's.
type remoteServer struct {
	mu   sync.Mutex
	host *api.Server
	url  string
}

// remoteDevices captures the API of the host the test serves next.
func remoteDevices(t *testing.T) *remoteServer {
	t.Helper()
	r := &remoteServer{}
	old := served
	served = func(s *api.Server) {
		r.mu.Lock()
		r.host = s
		r.mu.Unlock()
	}
	t.Cleanup(func() { served = old })
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ws, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		ws.SetReadLimit(proto.HeaderSize + proto.MaxControl)
		r.mu.Lock()
		host := r.host
		r.mu.Unlock()
		_ = host.ServeConn(req.Context(), wsTransport{ws}, proto.Role(strings.TrimPrefix(req.URL.Path, "/")))
	}))
	t.Cleanup(ts.Close)
	r.url = "ws" + strings.TrimPrefix(ts.URL, "http")
	return r
}

func (r *remoteServer) dial(t *testing.T, role proto.Role) *testClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ws, _, err := websocket.Dial(ctx, r.url+"/"+string(role), nil)
	if err != nil {
		t.Fatal(err)
	}
	return newTestClient(t, ctx, cancel, ws)
}

// wsTransport is a WebSocket as the API's transport.
type wsTransport struct{ ws *websocket.Conn }

func (w wsTransport) Read(ctx context.Context) ([]byte, error) {
	_, b, err := w.ws.Read(ctx)
	return b, err
}

func (w wsTransport) Write(ctx context.Context, msg []byte) error {
	return w.ws.Write(ctx, websocket.MessageBinary, msg)
}

func (w wsTransport) Close() error { return w.ws.CloseNow() }
