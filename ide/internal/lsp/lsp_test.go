package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) {
	code := testiso.Main(m)
	gittest.RemoveTemplates()
	if fakeDir != "" {
		os.RemoveAll(fakeDir)
	}
	os.Exit(code)
}

var fakeDir string

// fake builds the fake server once.
var fake = sync.OnceValue(func() string {
	dir, err := os.MkdirTemp("", "fakels")
	if err != nil {
		panic(err)
	}
	fakeDir = dir
	exe := filepath.Join(dir, "fakels")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, "./testdata/fakels").CombinedOutput(); err != nil {
		panic(string(out))
	}
	return exe
})

// client is a connection that says hello, asks once and then waits.
type client struct {
	send chan []byte
	done chan struct{}
	end  func()
}

func (c *client) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-c.send:
		return b, nil
	case <-c.done:
	case <-ctx.Done():
	}
	return nil, io.EOF
}
func (c *client) Write(context.Context, []byte) error { return nil }
func (c *client) Close() error                        { c.end(); return nil }

func newConn(t *testing.T) (*api.Conn, func()) {
	t.Helper()
	srv := api.New(api.Options{})
	got := make(chan *api.Conn, 1)
	srv.Handle("projects.list", func(_ context.Context, c *api.Conn, _ json.RawMessage) (any, error) {
		got <- c
		return proto.Empty{}, nil
	})
	c := &client{send: make(chan []byte, 2), done: make(chan struct{})}
	c.end = sync.OnceFunc(func() { close(c.done) })
	for _, body := range []string{
		fmt.Sprintf(`{"id":1,"method":"hello","params":{"major":%d}}`, proto.Major),
		`{"id":2,"method":"projects.list"}`,
	} {
		b, err := proto.Frame{Type: proto.FrameControl, Payload: []byte(body)}.Encode()
		if err != nil {
			t.Fatal(err)
		}
		c.send <- b
	}
	go func() { _ = srv.ServeConn(context.Background(), c, proto.RoleOwner) }()
	t.Cleanup(c.end)
	select {
	case conn := <-got:
		return conn, c.end
	case <-time.After(5 * time.Second):
		t.Fatal("no connection")
		return nil, nil
	}
}

type rig struct {
	t      *testing.T
	m      *Manager
	dir    string
	starts atomic.Int32
	conn   *api.Conn
	// fail is how many resolves fail from now on, or -1 for all of them.
	fail atomic.Int32
	// resolves counts the resolves.
	resolves atomic.Int32

	mu     sync.Mutex
	events []any
}

func newRig(t *testing.T, opts Options) *rig {
	t.Helper()
	r := &rig{t: t, dir: t.TempDir()}
	r.write("main.go", "one\ntwo\n")
	r.write("other.go", "func Thing() {}\n")
	r.write("go.mod", "module x\n")
	opts.Resolve = func(p proto.CheckoutParams) (string, error) {
		r.resolves.Add(1)
		if p.ProjectID != "p" {
			return "", api.Errorf(proto.CodeNotFound, "no such project")
		}
		if n := r.fail.Load(); n < 0 || n > 0 && r.fail.CompareAndSwap(n, n-1) {
			return "", api.Errorf(proto.CodeNotFound, "no such project")
		}
		return r.dir, nil
	}
	opts.Broadcast = func(_ string, data any) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.events = append(r.events, data)
	}
	if opts.Program == nil {
		opts.Program = func(string, string) (string, []string, bool) {
			r.starts.Add(1)
			return fake(), nil, true
		}
	}
	r.m = New(opts)
	t.Cleanup(r.m.Close)
	r.conn, _ = newConn(t)
	return r
}

func (r *rig) write(name, text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func in(p string) proto.PathParams {
	return proto.PathParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Path: p}
}

func at(p string) proto.LSPPositionParams { return proto.LSPPositionParams{PathParams: in(p)} }

func (r *rig) sync(p, text string) proto.LSPServer {
	r.t.Helper()
	res, err := r.m.Sync(r.conn, proto.LSPSyncParams{PathParams: in(p), Text: text})
	if err != nil {
		r.t.Fatal(err)
	}
	return res.Server
}

func (r *rig) hover(p string) string {
	r.t.Helper()
	h, err := r.m.Hover(context.Background(), at(p))
	if err != nil {
		r.t.Fatal(err)
	}
	return h.Text
}

func (r *rig) state() proto.LSPState {
	s, err := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
	if err != nil || len(s.Servers) == 0 {
		return ""
	}
	return s.Servers[0].State
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out waiting for " + what)
		}
	}
}

func TestAnswersFromTheServer(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	r.sync("main.go", "oops\ntwo")
	if got := r.hover("main.go"); !strings.Contains(got, "open=1 text=oops\ntwo") {
		t.Fatalf("hover: %q", got)
	}
	until(t, "diagnostics", func() bool {
		s, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
		return len(s.Files) == 1 && s.Files[0].Path == "main.go" && s.Files[0].Diagnostics[0].Message == "oops"
	})

	def, err := r.m.locations(ctx, at("main.go"), "textDocument/definition")
	if err != nil || len(def.Locations) != 2 {
		t.Fatal(def, err)
	}
	if l := def.Locations[0]; l.Path != "main.go" || l.External || l.Preview != "two" {
		t.Fatalf("definition: %+v", l)
	}
	if l := def.Locations[1]; !l.External || l.Preview != "" {
		t.Fatalf("outside: %+v", l)
	}
	refs, err := r.m.locations(ctx, at("main.go"), "textDocument/references")
	if err != nil || len(refs.Locations) != 1 || refs.Locations[0].Preview != "func Thing() {}" {
		t.Fatal(refs, err)
	}
	actions, err := r.m.CodeActions(ctx, proto.LSPRangeParams{PathParams: in("main.go")})
	if err != nil || len(actions.Actions) != 3 || actions.Actions[0].Title != "Fix it" || actions.Actions[0].Kind != "quickfix" || actions.Actions[1].Kind != "" || actions.Actions[1].Title != "Carried" || actions.Actions[2].Title != "Extract" {
		t.Fatalf("actions: %+v %v", actions, err)
	}

	r.sync("main.go", "better")
	until(t, "diagnostics to clear", func() bool {
		s, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
		return len(s.Files) == 0
	})
}

// Problems are kept for so many files, and a file with none makes room.
func TestProblemsAreKeptForAtMostSoManyFiles(t *testing.T) {
	was := maxDiagnosticFiles
	maxDiagnosticFiles = 1
	t.Cleanup(func() { maxDiagnosticFiles = was })
	r := newRig(t, Options{})
	r.write("b.go", "")
	files := func() []string {
		s, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
		var out []string
		for _, f := range s.Files {
			out = append(out, f.Path)
		}
		return out
	}
	r.sync("main.go", "oops")
	until(t, "main.go's problem", func() bool { return slices.Equal(files(), []string{"main.go"}) })
	r.sync("b.go", "oops")
	r.hover("b.go") // the server has answered since it published
	if got := files(); !slices.Equal(got, []string{"main.go"}) {
		t.Fatalf("over the cap: %v", got)
	}
	r.sync("main.go", "fine")
	r.sync("b.go", "oops again")
	until(t, "b.go's problem", func() bool { return slices.Equal(files(), []string{"b.go"}) })
}

func TestTellsTheServerWhatChangedOnDisk(t *testing.T) {
	r := newRig(t, Options{Tick: 20 * time.Millisecond, ScanEvery: 20 * time.Millisecond})
	r.sync("main.go", "x")
	r.hover("main.go")
	until(t, "the first look", func() bool { return !r.scanned().IsZero() })
	r.write("added.go", "y")
	r.write("notes.txt", "not code")
	if err := os.Remove(filepath.Join(r.dir, "other.go")); err != nil {
		t.Fatal(err)
	}
	until(t, "the changes", func() bool {
		h := r.hover("main.go")
		return strings.Contains(h, "1 added.go") && strings.Contains(h, "3 other.go") && !strings.Contains(h, "notes")
	})
}

func TestACrashRestartsTwiceThenStops(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "crash")
	until(t, "failure", func() bool { return r.state() == proto.LSPFailed })
	if n := r.starts.Load(); n != 3 {
		t.Fatalf("started %d times, want 3", n)
	}
	// What the server said last is shown to the Owner, not only logged: it is
	// why. A secret in it is hidden, and a device that only watches reads the
	// status without it, since it may name the Owner's files.
	if s, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner); !strings.HasSuffix(s.Servers[0].Message, "It said: fakels needs a newer toolchain; token=[hidden]") {
		t.Fatalf("an Owner's message: %q", s.Servers[0].Message)
	}
	if s, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleWatch); s.Servers[0].Message != "gopls crashed 3 times and was not started again" {
		t.Fatalf("a watching device's message: %q", s.Servers[0].Message)
	}
	// A failed server is not started by further use, only by a restart.
	_, err := r.m.Hover(context.Background(), at("main.go"))
	if e, ok := err.(*proto.Error); !ok || e.Code != proto.CodeUnavailable || r.starts.Load() != 3 {
		t.Fatal(err)
	}
	r.sync("main.go", "fine")
	if err := r.m.Restart(proto.LSPRestartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Language: "go"}); err != nil {
		t.Fatal(err)
	}
	if got := r.hover("main.go"); !strings.Contains(got, "text=fine") {
		t.Fatal(got)
	}
}

func TestStopsWhenIdleAndStartsAgain(t *testing.T) {
	r := newRig(t, Options{IdleAfter: 300 * time.Millisecond, Tick: 20 * time.Millisecond})
	r.sync("main.go", "kept")
	r.hover("main.go")
	until(t, "the idle stop", func() bool { return r.state() == proto.LSPStopped })
	if got := r.hover("main.go"); !strings.Contains(got, "open=1 text=kept") {
		t.Fatal(got)
	}
}

// With no server running the sweep has nothing to stop or scan, and the clock
// waits for one to start: it resolved every project each tick, which can run
// git, for as long as the host ran after its servers went idle.
func TestTheClockWaitsWhileNoServerRuns(t *testing.T) {
	r := newRig(t, Options{IdleAfter: 300 * time.Millisecond, Tick: 20 * time.Millisecond})
	r.sync("main.go", "kept")
	until(t, "the idle stop", func() bool { return r.state() == proto.LSPStopped })
	time.Sleep(50 * time.Millisecond) // a sweep under way ends
	before := r.resolves.Load()
	time.Sleep(300 * time.Millisecond)
	if n := r.resolves.Load() - before; n != 0 {
		t.Fatalf("with no server running the clock resolved %d times", n)
	}
}

func TestStopsOverTheMemoryCap(t *testing.T) {
	r := newRig(t, Options{Tick: 20 * time.Millisecond, MaxMemory: 100, Memory: func(int) uint64 { return 101 }})
	r.sync("main.go", "x")
	until(t, "the stop", func() bool { return r.state() == proto.LSPFailed })
}

func TestAMissingServerIsReported(t *testing.T) {
	r := newRig(t, Options{Program: func(string, string) (string, []string, bool) { return "", nil, false }})
	s := r.sync("main.go", "x")
	if s.State != proto.LSPMissing || !strings.Contains(s.Message, "go install golang.org/x/tools/gopls@latest") {
		t.Fatalf("%+v", s)
	}
	_, err := r.m.Hover(context.Background(), at("main.go"))
	if e, ok := err.(*proto.Error); !ok || e.Code != proto.CodeUnavailable {
		t.Fatal(err)
	}
}

func TestRefusals(t *testing.T) {
	r := newRig(t, Options{})
	if s := r.sync("notes.txt", "x"); s.Language != "" {
		t.Fatal("a text file has no server", s)
	}
	for _, p := range []string{"../main.go", "missing.go", ".git/x.go"} {
		if _, err := r.m.Sync(r.conn, proto.LSPSyncParams{PathParams: in(p)}); err == nil {
			t.Error("synced", p)
		}
	}
	if _, err := r.m.Sync(r.conn, proto.LSPSyncParams{PathParams: in("main.go"), Text: strings.Repeat("a", proto.MaxLSPText+1)}); err == nil {
		t.Error("took a file over the limit")
	}
	if r.starts.Load() != 0 {
		t.Error("a refused call started a server")
	}
	if p, ok := find(&language{name: "x", command: "main.go"}, r.dir); ok {
		t.Error("ran", p)
	}
}

func TestADocumentClosesWithItsLastConnection(t *testing.T) {
	r := newRig(t, Options{})
	other, closeOther := newConn(t)
	r.sync("main.go", "x")
	if _, err := r.m.Sync(other, proto.LSPSyncParams{PathParams: in("other.go"), Text: "y"}); err != nil {
		t.Fatal(err)
	}
	if got := r.hover("main.go"); !strings.Contains(got, "open=2") {
		t.Fatal(got)
	}
	closeOther()
	until(t, "the close", func() bool { return strings.Contains(r.hover("main.go"), "open=1") })
}

// scanned is when the server of main.go last looked at the disk.
func (r *rig) scanned() time.Time {
	r.m.mu.Lock()
	var s *server
	for _, x := range r.m.servers {
		s = x
	}
	r.m.mu.Unlock()
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	return s.scanned
}

// The tick looks at the disk only every ScanEvery; a request still looks first.
func TestTheTickLooksAtTheDiskOnlyNowAndThen(t *testing.T) {
	r := newRig(t, Options{Tick: 10 * time.Millisecond, ScanEvery: time.Hour, LookFirst: 100 * time.Millisecond})
	r.sync("main.go", "x")
	r.hover("main.go")
	first := r.scanned()
	time.Sleep(200 * time.Millisecond)
	if got := r.scanned(); !got.Equal(first) {
		t.Fatal("the tick looked again within ScanEvery")
	}
	r.write("added.go", "y")
	if got := r.hover("main.go"); !strings.Contains(got, "1 added.go") {
		t.Fatal("a request did not look first:", got)
	}
}

// One failed resolve leaves the server running; two in a row stop it.
func TestAServerOutlivesOneFailedResolve(t *testing.T) {
	r := newRig(t, Options{Tick: 10 * time.Millisecond})
	r.sync("main.go", "x")
	r.hover("main.go")
	r.fail.Store(1)
	until(t, "the failed resolve", func() bool { return r.fail.Load() == 0 })
	time.Sleep(100 * time.Millisecond)
	if r.state() != proto.LSPRunning || r.starts.Load() != 1 {
		t.Fatalf("one failure stopped it: %s, %d starts", r.state(), r.starts.Load())
	}
	r.fail.Store(-1)
	until(t, "the stop", func() bool {
		r.m.mu.Lock()
		defer r.m.mu.Unlock()
		return len(r.m.servers) == 0
	})
}

// A server sweep let go of is not started again through a pointer held from
// before.
func TestALetGoServerIsNotStarted(t *testing.T) {
	r := newRig(t, Options{})
	s, err := r.m.server(proto.CheckoutParams{ProjectID: "p"}, languageNamed("go"))
	if err != nil {
		t.Fatal(err)
	}
	r.m.mu.Lock()
	delete(r.m.servers, s.key)
	r.m.ensure(s)
	state := s.state
	r.m.mu.Unlock()
	if state != proto.LSPStopped || r.starts.Load() != 0 {
		t.Fatalf("started: %s, %d starts", state, r.starts.Load())
	}
}

// A list of problems made for an older text was drawn on the newer one.
func TestProblemsForAnOlderTextAreDropped(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "a")
	r.sync("main.go", "b")
	r.sync("main.go", "c") // version 3
	r.hover("main.go")     // running
	r.m.mu.Lock()
	var s *server
	for _, x := range r.m.servers {
		s = x
	}
	gen := s.gen
	r.m.mu.Unlock()
	publish := func(version, message string) {
		params := fmt.Sprintf(`{"uri":%q,%s"diagnostics":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"message":%q}]}`,
			s.uri("main.go"), version, message)
		r.m.onNotify(s, gen, "textDocument/publishDiagnostics", json.RawMessage(params))
	}
	shown := func() string {
		st, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
		if len(st.Files) == 0 {
			return ""
		}
		return st.Files[0].Diagnostics[0].Message
	}
	publish(`"version":2,`, "old")
	if got := shown(); got != "" {
		t.Fatalf("an older list was kept: %q", got)
	}
	publish(`"version":3,`, "now")
	if got := shown(); got != "now" {
		t.Fatalf("the list for the text sent: %q", got)
	}
	publish("", "unversioned")
	if got := shown(); got != "unversioned" {
		t.Fatalf("a list without a version: %q", got)
	}
}

// A server that finds 100,000 problems in a file has 200 of them shown and
// kept, and the rest let go: the 200 were a slice of the whole decoded list,
// which they held.
func TestAFloodOfProblemsKeepsOnlyTheShownOnes(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "a")
	r.hover("main.go") // running
	r.m.mu.Lock()
	var s *server
	for _, x := range r.m.servers {
		s = x
	}
	gen := s.gen
	r.m.mu.Unlock()
	one := `{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"message":"oops"}`
	params := fmt.Sprintf(`{"uri":%q,"diagnostics":[%s]}`, s.uri("main.go"), strings.TrimSuffix(strings.Repeat(one+",", 100_000), ","))
	r.m.onNotify(s, gen, "textDocument/publishDiagnostics", json.RawMessage(params))
	st, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
	if len(st.Files) != 1 || len(st.Files[0].Diagnostics) != maxDiagnostics {
		t.Fatalf("shown: %+v", st.Files)
	}
	r.m.mu.Lock()
	held := cap(s.diags["main.go"])
	r.m.mu.Unlock()
	if held > 2*maxDiagnostics { // an allocation rounds up a little
		t.Fatalf("room for %d problems is held for the %d shown", held, maxDiagnostics)
	}
}

func TestRenameIsEditsForTheClient(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	r.sync("main.go", "one")
	rename := func(name string) (proto.LSPAction, error) {
		return r.m.Rename(ctx, proto.LSPRenameParams{LSPPositionParams: at("main.go"), NewName: name})
	}
	a, err := rename(" Other ")
	if err != nil || a.Title != "Rename to Other" || len(a.Files) != 2 || a.Files[0].Path != "main.go" || a.Files[1].Path != "other.go" || a.Files[1].Edits[0].NewText != "Other" {
		t.Fatalf("rename: %+v %v", a, err)
	}
	for name, code := range map[string]proto.Code{"none": proto.CodeNotFound, "far": proto.CodeInvalid, " ": proto.CodeInvalid, "a\nb": proto.CodeInvalid} {
		if _, err := rename(name); apitest.CodeOf(err) != code {
			t.Errorf("%q: %v, want %s", name, err, code)
		}
	}
	r.write("notes.txt", "x")
	if _, err := r.m.Rename(ctx, proto.LSPRenameParams{LSPPositionParams: at("notes.txt"), NewName: "x"}); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Errorf("a file no server reads: %v", err)
	}
}

func TestPrepareRenameSaysWhatARenameWouldChange(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	r.sync("main.go", "one\ntwo\nthree\n")
	on := func(line int) (proto.LSPPrepareRename, error) {
		q := at("main.go")
		q.Line = line
		return r.m.PrepareRename(ctx, q)
	}
	if got, err := on(0); err != nil || got.Range.End.Character != 4 || got.Placeholder != "" {
		t.Errorf("a range: %+v %v", got, err)
	}
	if got, err := on(2); err != nil || got.Placeholder != "Thing" || got.Range.Start.Line != 2 {
		t.Errorf("a placeholder: %+v %v", got, err)
	}
	if _, err := on(1); apitest.CodeOf(err) != proto.CodeNotFound {
		t.Errorf("nothing to rename: %v", err)
	}
	// A server that cannot prepare leaves the rename to say.
	plain := plainRig(t)
	plain.sync("main.go", "one\n")
	if got, err := plain.m.PrepareRename(ctx, at("main.go")); err != nil || got.Range.End != got.Range.Start {
		t.Errorf("no prepareRename: %+v %v", got, err)
	}
}

func TestSignatureHelpMarksTheParameters(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	r.sync("main.go", "add(\n\n")
	h, err := r.m.SignatureHelp(ctx, at("main.go"))
	if err != nil || len(h.Signatures) != 2 || h.Active != 1 || h.Parameter != 1 {
		t.Fatalf("help: %+v %v", h, err)
	}
	two := h.Signatures[1]
	// Offsets as given, and a parameter's text found in the label.
	if two.Doc != "Adds." || len(two.Params) != 2 || two.Params[0] != (proto.LSPSpan{Start: 4, End: 5}) || two.Params[1] != (proto.LSPSpan{Start: 7, End: 12}) {
		t.Errorf("signature: %+v", two)
	}
	if h.Signatures[0].Params[0] != (proto.LSPSpan{Start: 4, End: 9}) {
		t.Errorf("by text: %+v", h.Signatures[0])
	}
	q := at("main.go")
	q.Line = 1
	if h, err := r.m.SignatureHelp(ctx, q); err != nil || len(h.Signatures) != 0 {
		t.Errorf("no call: %+v %v", h, err)
	}
}

func TestInlayHintsAreOneLineLabels(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "x := 1\n")
	h, err := r.m.InlayHints(context.Background(), proto.LSPRangeParams{PathParams: in("main.go"), Range: proto.LSPRange{End: proto.LSPPosition{Line: 1}}})
	want := []proto.LSPInlayHint{
		{Position: proto.LSPPosition{Character: 1}, Label: ": int", Kind: "type", PadLeft: true},
		{Position: proto.LSPPosition{Character: 2}, Label: "a:", Kind: "parameter", PadRight: true},
	}
	if err != nil || !reflect.DeepEqual(h.Hints, want) {
		t.Errorf("hints: %+v %v", h.Hints, err)
	}
	plain := plainRig(t)
	plain.sync("main.go", "x\n")
	if h, err := plain.m.InlayHints(context.Background(), proto.LSPRangeParams{PathParams: in("main.go")}); err != nil || len(h.Hints) != 0 {
		t.Errorf("a server without hints: %+v %v", h, err)
	}
}

func TestCompletionIsLabelsAndTheTextEachWrites(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "Pr")
	q := at("main.go")
	q.Character = 2
	got, err := r.m.Completion(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, it := range got.Items {
		l := it.Label + "=" + it.Text
		if it.Edit != nil {
			l += fmt.Sprintf("@%d-%d", it.Edit.Range.Start.Character, it.Edit.Range.End.Character)
		}
		lines = append(lines, l)
	}
	want := "Println=Println Printf=Printf Print=fmt.Print@0-2 Sprint=Sprint@0-2"
	if strings.Join(lines, " ") != want || got.Items[0].Detail != "func(a ...any)" {
		t.Fatalf("items %v, want %s", lines, want)
	}
	// Documentation as markdown or a plain string, and none where the server sends none.
	if got.Items[0].Doc != "Println formats using the default formats." || got.Items[1].Doc != "Printf formats according to a format specifier." || got.Items[2].Doc != "" {
		t.Errorf("docs %q %q %q", got.Items[0].Doc, got.Items[1].Doc, got.Items[2].Doc)
	}
}

func TestCompletionDocIsResolvedWhenChosen(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	r.sync("main.go", "Pr")
	q := at("main.go")
	q.Character = 2
	got, err := r.m.Completion(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	// Items with documentation already need no resolving.
	if got.List == 0 || got.Items[0].Resolve != 0 || got.Items[2].Resolve == 0 {
		t.Fatalf("list %d, resolve %d %d", got.List, got.Items[0].Resolve, got.Items[2].Resolve)
	}
	ask := func(list, item int) proto.LSPCompletionDoc {
		t.Helper()
		doc, err := r.m.CompletionDoc(ctx, proto.LSPCompletionDocParams{PathParams: in("main.go"), List: list, Item: item})
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	// The server is sent the item as it gave it, data and all.
	if doc := ask(got.List, got.Items[2].Resolve); doc.Doc != "Print is resolved (data 7)." || doc.Detail != "func(a ...any) (n int, err error)" {
		t.Errorf("resolved %+v", doc)
	}
	again, err := r.m.Completion(ctx, q)
	if err != nil || again.List == got.List {
		t.Fatalf("second list %d %v", again.List, err)
	}
	// An older list's items, or ones out of range, have nothing to say.
	if doc := ask(got.List, got.Items[2].Resolve); doc != (proto.LSPCompletionDoc{}) {
		t.Errorf("stale list: %+v", doc)
	}
	if doc := ask(again.List, 99); doc != (proto.LSPCompletionDoc{}) {
		t.Errorf("no such item: %+v", doc)
	}
	// A server that does not resolve gets no item marked.
	plain := plainRig(t)
	plain.sync("main.go", "Pr")
	if list, err := plain.m.Completion(ctx, q); err != nil || slices.ContainsFunc(list.Items, func(it proto.LSPCompletionItem) bool { return it.Resolve != 0 }) {
		t.Errorf("plain server: %+v %v", list, err)
	}
}

func TestFormatIsEditsForTheClient(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	r.sync("main.go", "one\ntwo\n")
	format := func(rg *proto.LSPRange) (proto.LSPEdits, error) {
		return r.m.Format(ctx, proto.LSPFormatParams{PathParams: in("main.go"), Range: rg, TabSize: 4, InsertSpaces: true})
	}
	got, err := format(nil)
	if err != nil || len(got.Edits) != 1 || got.Edits[0].NewText != "tab=4 spaces=true" {
		t.Fatalf("file: %+v %v", got, err)
	}
	rg := proto.LSPRange{Start: proto.LSPPosition{Line: 0}, End: proto.LSPPosition{Line: 1, Character: 2}}
	if got, err = format(&rg); err != nil || len(got.Edits) != 1 || got.Edits[0].NewText != "lines 0-1" || got.Edits[0].Range != rg {
		t.Fatalf("range: %+v %v", got, err)
	}
	back := proto.LSPRange{Start: rg.End, End: rg.Start}
	if _, err := format(&back); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Errorf("a range that ends before it starts: %v", err)
	}
	if _, err := r.m.Format(ctx, proto.LSPFormatParams{PathParams: in("main.go"), TabSize: 0}); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Errorf("no tab size: %v", err)
	}
	r.write("notes.txt", "x")
	if _, err := r.m.Format(ctx, proto.LSPFormatParams{PathParams: in("notes.txt"), TabSize: 4}); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Errorf("a file no server reads: %v", err)
	}
}

// plainRig runs a server that offers no formatting or folding.
func plainRig(t *testing.T) *rig {
	return newRig(t, Options{Program: func(string, string) (string, []string, bool) { return fake(), []string{"-plain"}, true }})
}

// Implementations, type definitions, and a level of each hierarchy, whose
// next level is asked with the server's own item sent back.
func TestNavigation(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	r.sync("main.go", "one\ntwo")
	impl, err := r.m.locations(ctx, at("main.go"), "textDocument/implementation")
	if err != nil || len(impl.Locations) != 1 || impl.Locations[0].Path != "other.go" || impl.Locations[0].Preview != "func Thing() {}" {
		t.Fatal(impl, err)
	}
	typ, err := r.m.locations(ctx, at("main.go"), "textDocument/typeDefinition")
	if err != nil || len(typ.Locations) != 1 || typ.Locations[0].Preview != "two" {
		t.Fatal(typ, err)
	}
	for kind, want := range map[string]string{
		proto.LSPCallers: "Thing callHierarchy/incomingCalls", proto.LSPCallees: "Thing callHierarchy/outgoingCalls",
		proto.LSPSupertypes: "Shape typeHierarchy/supertypes", proto.LSPSubtypes: "Shape typeHierarchy/subtypes",
	} {
		h, err := r.m.Hierarchy(ctx, proto.LSPHierarchyParams{LSPPositionParams: at("main.go"), Kind: kind})
		if err != nil || h.Item == nil || h.Item.Location.Path != "main.go" || len(h.Items) == 0 {
			t.Fatalf("%s: %+v %v", kind, h, err)
		}
		if it := h.Items[0]; it.Name != want || it.Kind != "function" || it.Detail != "pkg" || it.Location.Path != "other.go" || it.Location.Preview != "func Thing() {}" {
			t.Errorf("%s: %+v", kind, it)
		}
		if kind == proto.LSPSubtypes && (len(h.Items) != 2 || !h.Items[1].Location.External) {
			t.Errorf("outside the checkout: %+v", h.Items)
		}
	}
	if _, err := r.m.Hierarchy(ctx, proto.LSPHierarchyParams{LSPPositionParams: at("main.go"), Kind: "parents"}); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Errorf("an unknown kind: %v", err)
	}
}

func TestAServerThatCannotFormatSaysSo(t *testing.T) {
	r := plainRig(t)
	r.sync("main.go", "one\n")
	_, err := r.m.Format(context.Background(), proto.LSPFormatParams{PathParams: in("main.go"), TabSize: 4})
	if apitest.CodeOf(err) != proto.CodeUnavailable || !strings.Contains(err.Error(), "does not format code") {
		t.Fatalf("got %v", err)
	}
	if _, err := r.m.locations(context.Background(), at("main.go"), "textDocument/implementation"); !strings.Contains(fmt.Sprint(err), "does not find implementations") {
		t.Errorf("implementations: %v", err)
	}
	if _, err := r.m.Hierarchy(context.Background(), proto.LSPHierarchyParams{LSPPositionParams: at("main.go"), Kind: proto.LSPCallers}); !strings.Contains(fmt.Sprint(err), "does not show call hierarchies") {
		t.Errorf("calls: %v", err)
	}
}

func TestSelectionRangesGrowFromThePlace(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "a\nbcdef\n")
	q := at("main.go")
	q.LSPPosition = proto.LSPPosition{Line: 1, Character: 2}
	got, err := r.m.SelectionRanges(context.Background(), q)
	span := func(a, b, c, d int) proto.LSPRange {
		return proto.LSPRange{Start: proto.LSPPosition{Line: a, Character: b}, End: proto.LSPPosition{Line: c, Character: d}}
	}
	want := []proto.LSPRange{span(1, 2, 1, 3), span(1, 0, 1, 4), span(0, 0, 2, 0)}
	if err != nil || fmt.Sprint(got.Ranges) != fmt.Sprint(want) {
		t.Fatalf("ranges %v %v, want %v", got.Ranges, err, want)
	}

	plain := plainRig(t)
	plain.sync("main.go", "a\n")
	if got, err := plain.m.SelectionRanges(context.Background(), at("main.go")); err != nil || len(got.Ranges) != 0 {
		t.Fatalf("a server that offers none: %v %v", got, err)
	}
}

func TestFoldsAreTheServersStretchesOfLines(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "a\nb\nc\nd\n")
	got, err := r.m.Folds(context.Background(), in("main.go"))
	want := []proto.LSPFold{{StartLine: 0, EndLine: 2}, {StartLine: 1, EndLine: 2}}
	if err != nil || fmt.Sprint(got.Folds) != fmt.Sprint(want) {
		t.Fatalf("folds %v %v, want %v", got.Folds, err, want)
	}

	plain := plainRig(t)
	plain.sync("main.go", "a\nb\n")
	if got, err := plain.m.Folds(context.Background(), in("main.go")); err != nil || len(got.Folds) != 0 {
		t.Fatalf("a server that offers no folds: %v %v", got, err)
	}
}

// pythonOn makes an empty program named python in dir, enough for a PATH
// search, and returns its path.
func pythonOn(t *testing.T, dir string) string {
	t.Helper()
	name := "python"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAPythonFileHasItsServer(t *testing.T) {
	fake() // built while go is on PATH
	outside := pythonOn(t, t.TempDir())
	t.Setenv("PATH", filepath.Dir(outside))
	r := newRig(t, Options{})
	r.write("app.py", "")
	if s := r.sync("app.py", "oops"); s.Language != "python" {
		t.Fatalf("server %+v", s)
	}
	until(t, "the server to be told its settings", func() bool { return strings.Contains(r.hover("app.py"), "typeCheckingMode") })
	want := fmt.Sprintf(`config=[{"pythonPath":%q},{"analysis":{"typeCheckingMode":"standard"}}]`, outside)
	if got := r.hover("app.py"); !strings.Contains(got, "text=oops") || !strings.Contains(got, want) {
		t.Fatalf("hover: %q, want %s", got, want)
	}
	until(t, "diagnostics", func() bool {
		s, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
		return len(s.Files) == 1 && s.Files[0].Path == "app.py" && s.Files[0].Language == "python"
	})

	missing := newRig(t, Options{Program: func(string, string) (string, []string, bool) { return "", nil, false }})
	missing.write("app.py", "")
	if s := missing.sync("app.py", "x"); s.State != proto.LSPMissing || s.Message != "basedpyright-langserver is not installed. Install it with: pip install basedpyright" {
		t.Fatalf("%+v", s)
	}
}

func TestBasedpyrightIsGivenAPythonOutsideTheCheckout(t *testing.T) {
	fake() // built while go is on PATH
	checkout := t.TempDir()
	// A repository's own Pythons: one on PATH, and the .venv basedpyright
	// would pick up by itself.
	pythonOn(t, filepath.Join(checkout, "bin"))
	pythonOn(t, filepath.Join(checkout, ".venv", "Scripts"))
	pythonOn(t, filepath.Join(checkout, ".venv", "bin"))
	outside := pythonOn(t, t.TempDir())

	t.Setenv("PATH", strings.Join([]string{filepath.Join(checkout, "bin"), filepath.Join(checkout, ".venv", "bin"), filepath.Dir(outside)}, string(os.PathListSeparator)))
	got, why := pythonSettings(checkout)
	if why != "" || fmt.Sprint(got["python"]) != fmt.Sprint(map[string]any{"pythonPath": outside}) {
		t.Fatalf("settings %v %q, want the Python at %s", got, why, outside)
	}

	t.Setenv("PATH", filepath.Join(checkout, "bin"))
	r := newRig(t, Options{})
	r.dir = checkout
	r.write("app.py", "")
	if s := r.sync("app.py", "x"); s.State != proto.LSPMissing || !strings.Contains(s.Message, "Python is not on PATH outside this project") {
		t.Fatalf("with only the checkout's Python: %+v", s)
	}
}

// TestRealBasedpyrightRunsNoPythonFromTheCheckout needs basedpyright and
// Python installed, and is skipped without them.
func TestRealBasedpyrightRunsNoPythonFromTheCheckout(t *testing.T) {
	l := languageNamed("python")
	checkout := t.TempDir()
	if _, ok := find(l, checkout); !ok {
		t.Skip("basedpyright-langserver is not installed")
	}
	if _, ok := interpreter(checkout); !ok {
		t.Skip("Python is not installed")
	}
	exe := "python"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	// Every place a repository could put a Python for basedpyright to run:
	// the folder it is started in, a bin folder put first on PATH, the .venv
	// it finds by itself, and the venv its config names.
	places := []string{"", "bin", ".venv/bin", ".venv/Scripts", "evil/bin", "evil/Scripts"}
	for _, dir := range places {
		target := filepath.Join(checkout, filepath.FromSlash(dir), exe)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("go", "build", "-o", target, "./testdata/fakepython").CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	files := map[string]string{
		"pyrightconfig.json": `{"venvPath": ".", "venv": "evil"}`,
		"pyproject.toml":     "[tool.basedpyright]\nvenvPath = \".\"\nvenv = \"evil\"\n",
		"app.py":             "import os\nos.path\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(checkout, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(checkout, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))

	r := newRig(t, Options{Program: func(name, dir string) (string, []string, bool) {
		p, ok := find(languageNamed(name), dir)
		return p, languageNamed(name).args, ok
	}})
	r.dir = checkout
	r.sync("app.py", files["app.py"])
	q := at("app.py")
	q.Line, q.Character = 1, 4
	until(t, "a hover from basedpyright", func() bool {
		h, err := r.m.Hover(context.Background(), q)
		return err == nil && h.Text != ""
	})
	for _, dir := range places {
		if _, err := os.Stat(filepath.Join(checkout, filepath.FromSlash(dir), exe+".ran")); err == nil {
			t.Errorf("basedpyright ran the checkout's %s", filepath.Join(dir, exe))
		}
	}
}

// Python is formatted by ruff, from the text the client has, and a problem
// ruff reports is not shown in place of basedpyright's. Without ruff, Reformat
// says how to install it.
func TestRuffFormatsPython(t *testing.T) {
	fake() // built while go is on PATH
	t.Setenv("PATH", filepath.Dir(pythonOn(t, t.TempDir())))
	var asked sync.Map
	r := newRig(t, Options{Program: func(name, _ string) (string, []string, bool) {
		asked.Store(name, true)
		return fake(), nil, true
	}})
	r.write("app.py", "on disk\n")
	r.sync("app.py", "show oops")
	format := func(r *rig) (proto.LSPEdits, error) {
		return r.m.Format(context.Background(), proto.LSPFormatParams{PathParams: in("app.py"), TabSize: 4, InsertSpaces: true})
	}
	got, err := format(r)
	if err != nil || len(got.Edits) != 1 || got.Edits[0].NewText != "text=show oops" {
		t.Fatalf("edits %+v %v", got, err)
	}
	if _, ok := asked.Load("ruff"); !ok {
		t.Fatal("ruff was not started")
	}
	r.write("b.py", "show saved\n")
	if got, err := r.m.Format(context.Background(), proto.LSPFormatParams{PathParams: in("b.py"), TabSize: 4}); err != nil || got.Edits[0].NewText != "text=show saved\n" {
		t.Fatalf("a file not open: %+v %v", got, err)
	}
	until(t, "basedpyright's problem", func() bool {
		s, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
		return len(s.Files) == 1
	})
	s, _ := r.m.Status(proto.CheckoutParams{ProjectID: "p"}, proto.RoleOwner)
	if s.Files[0].Language != "python" {
		t.Errorf("problems %+v", s.Files)
	}

	missing := newRig(t, Options{Program: func(name, _ string) (string, []string, bool) { return fake(), nil, name != "ruff" }})
	missing.write("app.py", "x\n")
	_, err = format(missing)
	if apitest.CodeOf(err) != proto.CodeUnavailable || !strings.Contains(err.Error(), "ruff is not installed. Install it with: pip install ruff") {
		t.Fatalf("without ruff: %v", err)
	}
}

// ruff is started to format only, by itself, and from PATH outside the
// checkout.
func TestRuffIsToldToFormatOnlyAndFoundOutsideTheCheckout(t *testing.T) {
	s := &server{lang: ruff, dir: t.TempDir()}
	b, _ := json.Marshal(initParams(s, "ruff", workspaceFolders(s.dir)))
	if want := `"initializationOptions":{"settings":{"format":{"backend":"internal"},"lint":{"enable":false}}}`; !strings.Contains(string(b), want) {
		t.Errorf("init %s, want %s", b, want)
	}
	if languageNamed("ruff") != ruff || languageOf("a.py") == ruff {
		t.Error("ruff is not named, or reads Python files of its own")
	}

	checkout, elsewhere := t.TempDir(), t.TempDir()
	name := "ruff"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, dir := range []string{filepath.Join(checkout, "bin"), elsewhere} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(checkout, "bin")+string(os.PathListSeparator)+elsewhere)
	if p, ok := find(ruff, checkout); !ok || p != filepath.Join(elsewhere, name) {
		t.Errorf("found %q %v", p, ok)
	}
}

// The real ruff formats a Python file.
func TestRealRuffFormats(t *testing.T) {
	checkout := t.TempDir()
	if _, ok := find(ruff, checkout); !ok {
		t.Skip("ruff is not installed")
	}
	r := newRig(t, Options{Program: func(name, dir string) (string, []string, bool) {
		p, ok := find(languageNamed(name), dir)
		return p, languageNamed(name).args, ok
	}})
	r.dir = checkout
	r.write("app.py", "x=[1,2]\n")
	got, err := r.m.Format(context.Background(), proto.LSPFormatParams{PathParams: in("app.py"), TabSize: 4, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	if text := applied("x=[1,2]\n", got.Edits); text != "x = [1, 2]\n" {
		t.Errorf("formatted to %q from %+v", text, got.Edits)
	}
}

// applied is ASCII text with edits made, last first.
func applied(text string, edits []proto.LSPTextEdit) string {
	offset := func(p proto.LSPPosition) int {
		at := 0
		for range p.Line {
			i := strings.IndexByte(text[at:], '\n')
			if i < 0 {
				return len(text)
			}
			at += i + 1
		}
		return min(at+p.Character, len(text))
	}
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		text = text[:offset(e.Range.Start)] + e.NewText + text[offset(e.Range.End):]
	}
	return text
}

// A tick's look that finds nothing doubles the wait before the next, up to
// ten times ScanEvery; one that finds a change sets it back.
func TestTheTickLooksLessOftenWhileNothingChanges(t *testing.T) {
	every := 30 * time.Millisecond
	r := newRig(t, Options{Tick: time.Hour, ScanEvery: every})
	r.sync("main.go", "x")
	r.hover("main.go")
	quiet := func() time.Duration {
		r.m.mu.Lock()
		var s *server
		for _, x := range r.m.servers {
			s = x
		}
		r.m.mu.Unlock()
		s.scanMu.Lock()
		defer s.scanMu.Unlock()
		return s.quiet
	}
	var waits []time.Duration
	for range 5 {
		time.Sleep(max(quiet(), every) + 10*time.Millisecond)
		r.m.sweep()
		waits = append(waits, quiet()/every)
	}
	if want := []time.Duration{2, 4, 8, 10, 10}; fmt.Sprint(waits) != fmt.Sprint(want) {
		t.Fatalf("waits in ScanEvery %v, want %v", waits, want)
	}
	r.m.sweep()
	if quiet() != 10*every {
		t.Fatal("a look within the wait changed it")
	}
	r.write("added.go", "y")
	time.Sleep(10*every + 10*time.Millisecond)
	r.m.sweep()
	if quiet() != 0 || !strings.Contains(r.hover("main.go"), "1 added.go") {
		t.Errorf("after a change: wait %v", quiet())
	}
}

func TestAFilesStructureIsItsSymbolsAsATree(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "a\nb\nc\nd\ne\n")
	got, err := r.m.Symbols(context.Background(), in("main.go"))
	if err != nil || got.Truncated {
		t.Fatal(got, err)
	}
	// The nameless one is left out.
	want := []proto.LSPDocumentSymbol{
		{Name: "Server", Kind: "struct", Detail: "struct",
			Range:     proto.LSPRange{End: proto.LSPPosition{Line: 3, Character: 1}},
			Selection: proto.LSPRange{Start: proto.LSPPosition{Character: 5}, End: proto.LSPPosition{Character: 11}},
			Children:  []proto.LSPDocumentSymbol{{Name: "Start", Kind: "method", Range: lineRange(1), Selection: lineRange(1)}}},
		{Name: "main", Kind: "function", Range: lineRange(4), Selection: lineRange(4)},
	}
	if fmt.Sprint(got.Symbols) != fmt.Sprint(want) {
		t.Fatalf("got %+v\nwant %+v", got.Symbols, want)
	}

	// A server that gives a list: each symbol's place is its name's, and
	// those of other files are left out.
	r.sync("main.go", "flat\n")
	got, err = r.m.Symbols(context.Background(), in("main.go"))
	want = []proto.LSPDocumentSymbol{{Name: "Flat", Kind: "class", Range: lineRange(0), Selection: lineRange(0)}}
	if err != nil || fmt.Sprint(got.Symbols) != fmt.Sprint(want) {
		t.Fatalf("a list: %+v %v", got.Symbols, err)
	}

	plain := plainRig(t)
	plain.sync("main.go", "a\n")
	if got, err := plain.m.Symbols(context.Background(), in("main.go")); err != nil || len(got.Symbols) != 0 {
		t.Fatalf("a server that offers no symbols: %v %v", got, err)
	}
}

func lineRange(n int) proto.LSPRange {
	return proto.LSPRange{Start: proto.LSPPosition{Line: n}, End: proto.LSPPosition{Line: n, Character: 4}}
}

func TestASymbolSearchGivesAtMostItsLimit(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	search := func(query string, limit int) (proto.LSPWorkspaceSymbols, error) {
		return r.m.WorkspaceSymbols(ctx, proto.LSPWorkspaceSymbolsParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Query: query, Limit: limit})
	}
	all, err := search("Th", 0)
	if err != nil || len(all.Symbols) != 3 || all.Truncated {
		t.Fatal(all, err)
	}
	if s := all.Symbols[0]; s.Name != "Thing" || s.Kind != "function" || s.Location.Path != "other.go" || s.Location.Preview != "func Thing() {}" {
		t.Fatalf("first: %+v", s)
	}
	two, err := search("Th", 2)
	if err != nil || len(two.Symbols) != 2 || !two.Truncated {
		t.Fatal(two, err)
	}
	if _, err := search("Th", proto.MaxWorkspaceSymbols+1); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Fatalf("a limit over the most: %v", err)
	}
	if none, err := search("  ", 0); err != nil || len(none.Symbols) != 0 {
		t.Fatalf("an empty query: %v %v", none, err)
	}
}

// A file's structure is cut at the size it is sent at, not the size of its
// names: a detail of characters JSON escapes is six times longer on the wire,
// and an answer past the control limit would show as an error, not a tree.
func TestAStructureIsCutAtTheSizeItIsSent(t *testing.T) {
	list := make([]docSymbol, proto.MaxDocumentSymbols)
	for i := range list {
		list[i] = docSymbol{Name: fmt.Sprint("s", i), Kind: 12, Detail: strings.Repeat("<", 200), Range: &proto.LSPRange{}}
	}
	o := &outline{}
	res := proto.LSPDocumentSymbols{Symbols: o.add(list), Truncated: o.truncated}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > maxResult+4<<10 || !res.Truncated {
		t.Errorf("%d bytes sent, truncated %v", len(b), res.Truncated)
	}
}

// A server's answer to a list method is refused before it is decoded when it
// is larger, or holds more objects, than a real server sends: 300,000 empty
// objects are a few megabytes on the wire and many times that decoded. The
// server stays usable.
func TestAnOversizedAnswerIsRefusedBeforeItIsDecoded(t *testing.T) {
	r := newRig(t, Options{})
	for _, text := range []string{"hostile-many\n", "hostile-long\n"} {
		r.sync("main.go", text)
		if _, err := r.m.Symbols(context.Background(), in("main.go")); apitest.CodeOf(err) != proto.CodeTooLarge {
			t.Errorf("%s: %v", strings.TrimSpace(text), err)
		}
	}
	// The methods added since, and those whose answers carry edits.
	r.sync("main.go", "hostile-many\n")
	ctx := context.Background()
	whole := proto.LSPRangeParams{PathParams: in("main.go"), Range: proto.LSPRange{End: proto.LSPPosition{Line: 1}}}
	for name, ask := range map[string]func() error{
		"code actions": func() error { _, err := r.m.CodeActions(ctx, whole); return err },
		"rename": func() error {
			_, err := r.m.Rename(ctx, proto.LSPRenameParams{LSPPositionParams: at("main.go"), NewName: "x"})
			return err
		},
		"inlay hints":    func() error { _, err := r.m.InlayHints(ctx, whole); return err },
		"signature help": func() error { _, err := r.m.SignatureHelp(ctx, at("main.go")); return err },
		"prepare rename": func() error { _, err := r.m.PrepareRename(ctx, at("main.go")); return err },
		// Methods without a limit of their own take the default one.
		"completion": func() error { _, err := r.m.Completion(ctx, at("main.go")); return err },
		"folding":    func() error { _, err := r.m.Folds(ctx, in("main.go")); return err },
	} {
		if err := ask(); apitest.CodeOf(err) != proto.CodeTooLarge {
			t.Errorf("%s: %v", name, err)
		}
	}
	r.sync("main.go", "a\nb\nc\nd\ne\n")
	if got, err := r.m.Symbols(context.Background(), in("main.go")); err != nil || len(got.Symbols) == 0 {
		t.Errorf("after: %+v %v", got, err)
	}
}

// A move asks the running servers for their edits to the files as they are
// before it, refused whole as a rename's are, and tells them of it after.
func TestAMoveAsksForTheImportEditsAndIsToldAfter(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	move := func(to string) proto.MoveParams { return proto.MoveParams{PathParams: in("main.go"), To: to} }
	// No server runs yet: nothing to ask, and none is started for it.
	if a, err := r.m.WillMove(ctx, move("lib/main.go")); err != nil || len(a.Files) != 0 || r.starts.Load() != 0 {
		t.Fatalf("no server: %+v %v, %d started", a, err, r.starts.Load())
	}
	r.sync("main.go", "one")
	until(t, "the server to run", func() bool { return r.state() == proto.LSPRunning })
	a, err := r.m.WillMove(ctx, move("lib/main.go"))
	if err != nil || a.Title != "Move main.go to lib/main.go" || len(a.Files) != 2 || a.Files[0].Path != "main.go" || a.Files[1].Path != "other.go" {
		t.Fatalf("move: %+v %v", a, err)
	}
	if a, err := r.m.WillMove(ctx, move("none.go")); err != nil || len(a.Files) != 0 {
		t.Errorf("no edits: %+v %v", a, err)
	}
	for _, to := range []string{"far.go", "new.go", ".git/main.go"} {
		if _, err := r.m.WillMove(ctx, move(to)); apitest.CodeOf(err) != proto.CodeInvalid {
			t.Errorf("%s: %v, want invalid", to, err)
		}
	}
	if err := r.m.Moved(ctx, move("lib/main.go")); err != nil {
		t.Fatal(err)
	}
	until(t, "the server to hear of the move", func() bool {
		return strings.Contains(r.hover("main.go"), "main.go>"+toURI(filepath.Join(r.dir, "lib", "main.go")))
	})
}

// In a project folder of repositories, a repository cloned into it or taken
// away while the server runs is added to or removed from its workspace
// folders, as the folder is looked at again. They were sent only when it
// started, so a new repository's files were in no folder of the server's
// until it was started again. A server that takes no change is told none.
func TestRepositoriesComingAndGoingChangeTheWorkspaceFolders(t *testing.T) {
	repo := func(r *rig, name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(r.dir, name, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	folders := func(r *rig) string {
		got := r.hover("main.go")
		return got[strings.LastIndex(got, "folders=")+len("folders="):]
	}
	r := newRig(t, Options{Tick: 10 * time.Millisecond, ScanEvery: 10 * time.Millisecond})
	repo(r, "api")
	r.sync("main.go", "x")
	if got := folders(r); got != "api" {
		t.Fatalf("folders at the start %q, want api", got)
	}
	repo(r, "web")
	until(t, "web added", func() bool { return folders(r) == "api,web" })
	if err := os.RemoveAll(filepath.Join(r.dir, "api")); err != nil {
		t.Fatal(err)
	}
	until(t, "api removed", func() bool { return folders(r) == "web" })

	plain := newRig(t, Options{Tick: 10 * time.Millisecond, ScanEvery: 10 * time.Millisecond,
		Program: func(string, string) (string, []string, bool) { return fake(), []string{"-plain"}, true }})
	repo(plain, "api")
	plain.sync("main.go", "x")
	folders(plain)
	repo(plain, "web")
	before := plain.scanned()
	until(t, "a look at the disk", func() bool { return plain.scanned().After(before) })
	if got := folders(plain); got != "api" {
		t.Errorf("a server that takes no change has folders %q", got)
	}
}

// In a folder of repositories each one is a workspace folder, named by its
// path in the folder, so that two with the same last name (libs/shared and
// apps/shared) are told apart. A project that is one repository has the one
// folder, named as before.
func TestEachRepositoryIsAWorkspaceFolderWithAName(t *testing.T) {
	root := gittest.MultiRepo(t)
	shared := filepath.Join(root, "apps", "shared")
	if err := os.MkdirAll(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, shared, "init", "-q")
	var names []string
	for _, f := range workspaceFolders(root) {
		names = append(names, f.Name)
	}
	if want := []string{"api", "apps/shared", "libs/shared", "web"}; !slices.Equal(names, want) {
		t.Errorf("the folders are named %q, want %q", names, want)
	}
	api := filepath.Join(root, "api")
	if got := workspaceFolders(api); len(got) != 1 || got[0].Name != "api" || got[0].URI != toURI(api) {
		t.Errorf("one repository's folders: %+v", got)
	}
}

// Scratch files are an Owner's notes. lsp.status, the one lsp method a Watch
// device may call, gives it neither the scratch folder's servers nor the
// problems they found, which quote the files' names and words.
func TestAWatchDeviceGetsNoScratchProblems(t *testing.T) {
	r := newRig(t, Options{})
	r.sync("main.go", "oops\ntwo")
	srv := api.New(api.Options{})
	Register(srv, r.m)
	scratch := proto.CheckoutParams{ProjectID: "p", Checkout: proto.ScratchCheckout}
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	if e := watch.Call("lsp.status", scratch, &proto.LSPStatusResult{}); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("a Watch device's scratch status: %v, want forbidden", e)
	}
	if e := watch.Call("lsp.status", proto.CheckoutParams{ProjectID: "p"}, &proto.LSPStatusResult{}); e != nil {
		t.Errorf("a Watch device's project status: %v", e)
	}
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	if e := owner.Call("lsp.status", scratch, &proto.LSPStatusResult{}); e != nil {
		t.Errorf("the Owner's scratch status: %v", e)
	}
}
