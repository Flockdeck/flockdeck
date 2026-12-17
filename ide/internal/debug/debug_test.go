package debug

import (
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/runs"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/debug/fakedap"
	"github.com/jmwri/flockdeck/ide/proto"
)

type fakeRuns map[string]proto.RunConfig

func (fakeRuns) Environ(dir string, r proto.RunConfig) ([]string, error) { return runs.Environ(dir, r) }

func (r fakeRuns) Get(_, id string) (proto.RunConfig, error) {
	if c, ok := r[id]; ok {
		return c, nil
	}
	return proto.RunConfig{}, api.Errorf(proto.CodeNotFound, "gone")
}

// adapterTerminals stands in for a shell running dlv or js-debug, as this
// process, which is under the "shell" it reports. For dlv it connects to the
// address in the typed command and serves a fake adapter there. For js-debug
// it listens at the address and serves parent on the first connection and
// adapter, its child session, on the next.
type adapterTerminals struct {
	t       *testing.T
	adapter *fakedap.Adapter
	parent  *fakedap.Adapter
	typed   []string
	envs    [][]string
	printed []string
	ended   []string
	// endsEarly is set when a session may be stopped before its adapter dials
	// in, which removes the address: a real adapter then fails to start.
	endsEarly bool
	// childLate, once set, holds back what a child session writes, as a busy
	// machine may hand the host one connection's bytes after another's.
	childLate atomic.Bool
	// parentUnconfigured, set before the start, makes js-debug's parent
	// never answer configurationDone.
	parentUnconfigured bool
	mu                 sync.Mutex
}

func (a *adapterTerminals) Print(_, _, text string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.printed = append(a.printed, text)
}

// at is plain breakpoints on lines.
func at(lines ...int) []proto.DebugBreakpoint {
	out := make([]proto.DebugBreakpoint, len(lines))
	for i, l := range lines {
		out[i].Line = l
	}
	return out
}

func (a *adapterTerminals) Launch(project, dir, title, command string, env []string, cols, rows int) (proto.Terminal, int, error) {
	a.mu.Lock()
	a.typed = append(a.typed, command)
	a.envs = append(a.envs, env)
	a.mu.Unlock()
	_, addr, delve := strings.Cut(command, "--client-addr=")
	if !delve {
		return a.serveJSDebug(command, title)
	}
	addr = strings.Trim(addr, "'")
	network := "tcp"
	if path, ok := strings.CutPrefix(addr, "unix:"); ok {
		network, addr = "unix", path
	}
	go func() {
		conn, err := net.Dial(network, addr)
		if err != nil {
			if !a.endsEarly {
				a.t.Error(err)
			}
			return
		}
		a.adapter.Serve(conn)
	}()
	return proto.Terminal{ID: "t1", Title: title}, os.Getppid(), nil
}

func (a *adapterTerminals) Close(string, string) {}

func (a *adapterTerminals) EndCommand(_, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ended = append(a.ended, id)
}

// endedIn is the terminals whose command was ended.
func (a *adapterTerminals) endedIn() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.ended)
}

// serveJSDebug listens at the path the typed js-debug command ends with.
func (a *adapterTerminals) serveJSDebug(command, title string) (proto.Terminal, int, error) {
	words := strings.Fields(command)
	accept, err := serveAdapter(strings.Trim(words[len(words)-1], "'"))
	if err != nil {
		return proto.Terminal{}, 0, err
	}
	a.parent = &fakedap.Adapter{Parent: true, NoConfigurationDone: a.parentUnconfigured}
	a.adapter.Exited = a.parent.End
	a.adapter.ZeroFrames = true
	go func() {
		for i := 0; ; i++ {
			conn, err := accept()
			if err != nil {
				return
			}
			if i == 0 {
				go a.parent.Serve(conn)
			} else {
				go a.adapter.Serve(lateWriter(conn, &a.childLate))
			}
		}
	}()
	return proto.Terminal{ID: "t1", Title: title}, os.Getppid(), nil
}

type fixture struct {
	g      *Debugger
	terms  *adapterTerminals
	states chan proto.DebugState
	dir    string
	file   string
}

func newFixture(t *testing.T, command string) *fixture {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.go")
	bps, err := OpenBreakpoints(BreakpointFile(filepath.Join(t.TempDir(), "breakpoints.json")))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{dir: dir, file: file, states: make(chan proto.DebugState, 64)}
	f.terms = &adapterTerminals{t: t, adapter: &fakedap.Adapter{Path: file, Lines: 20}}
	f.g = New(Deps{
		Runs:        fakeRuns{"r1": {ID: "r1", Name: "server", Command: command}},
		Breakpoints: bps,
		Resolve:     func(proto.CheckoutParams) (string, error) { return dir, nil },
		Folder:      func(dir, p string) (string, error) { return filepath.Join(dir, p), nil },
		Terminals:   f.terms,
		Record:      func(context.Context, string, string) {},
		JSDebug:     func() ([]string, error) { return []string{"js-debug-adapter"}, nil },
		// The event is checked to say nothing of where the program is, and the
		// tests read the state in full from debug.status.
		Broadcast: func(event string, data any) {
			e, ok := data.(proto.DebugState)
			if !ok {
				return
			}
			if e.Path != "" || e.Line != 0 || e.Reason != "" || e.Error != "" || e.ExitCode != nil || e.Thread != 0 {
				t.Errorf("the debug.state event says more than the state: %+v", e)
			}
			if full := f.g.Status(e.ProjectID); full.Session == e.Session && full.State == e.State {
				e = full
			}
			f.states <- e
		},
		Log: log.New(io.Discard, "", 0),
	})
	t.Cleanup(f.g.Close)
	return f
}

// until waits for a state the test expects, skipping others.
func (f *fixture) until(t *testing.T, state string) proto.DebugState {
	t.Helper()
	for {
		select {
		case s := <-f.states:
			if s.State == state {
				return s
			}
			if s.State == proto.DebugEnded {
				t.Fatalf("ended while waiting for %s: %+v", state, s)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("no %s state", state)
		}
	}
}

func (f *fixture) start(t *testing.T, command string) proto.DebugStarted {
	t.Helper()
	started, err := f.g.Start(context.Background(), proto.DebugStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "r1", Command: command, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	return started
}

func TestABreakpointStopsTheProgramAndItSteps(t *testing.T) {
	command := "go run -tags dev ./cmd/server -port 8080"
	f := newFixture(t, command)
	if _, err := f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(12, 5)}); err != nil {
		t.Fatal(err)
	}
	started := f.start(t, command)
	stop := f.until(t, proto.DebugStopped)
	if stop.Path != "main.go" || stop.Line != 5 || stop.Reason != "breakpoint" || stop.Thread != 1 {
		t.Fatalf("stopped %+v", stop)
	}
	var launch, setBps map[string]any
	for _, r := range f.terms.adapter.Requests() {
		switch r.Command {
		case "launch":
			launch = r.Arguments
		case "setBreakpoints":
			setBps = r.Arguments
		}
	}
	if launch["mode"] != "debug" || launch["program"] != "./cmd/server" || launch["buildFlags"] != "-tags dev" || launch["cwd"] != f.dir {
		t.Errorf("launched with %v", launch)
	}
	if setBps["source"].(map[string]any)["path"] != f.file {
		t.Errorf("breakpoints sent for %v", setBps["source"])
	}

	ctx := context.Background()
	s, err := f.g.session(started.Session)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.step(ctx, "next", 1); err != nil {
		t.Fatal(err)
	}
	if got := f.until(t, proto.DebugStopped); got.Line != 6 || got.Reason != "step" {
		t.Fatalf("after step over: %+v", got)
	}
	if err := s.step(ctx, "stepIn", 1); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.DebugStopped)
	stack, err := s.stack(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(stack.Frames) != 3 || stack.Frames[0].Name != "main.inner" || stack.Frames[1].Line != 6 || stack.Frames[0].Path != "main.go" {
		t.Fatalf("stack %+v", stack.Frames)
	}
	if outside := stack.Frames[2]; outside.Path != "" || outside.Source != "proc.go" {
		t.Errorf("a frame outside the checkout: %+v", outside)
	}
	if err := s.step(ctx, "stepOut", 1); err != nil {
		t.Fatal(err)
	}
	if got := f.until(t, proto.DebugStopped); got.Line != 7 {
		t.Fatalf("after step out: %+v", got)
	}
	if err := s.step(ctx, "continue", 1); err != nil {
		t.Fatal(err)
	}
	if got := f.until(t, proto.DebugStopped); got.Line != 12 {
		t.Fatalf("after continue: %+v", got)
	}
	if err := s.step(ctx, "continue", 1); err != nil {
		t.Fatal(err)
	}
	end := f.until(t, proto.DebugEnded)
	if end.Error != "" || end.ExitCode == nil || *end.ExitCode != 0 {
		t.Errorf("ended %+v", end)
	}
	if _, err := f.g.session(started.Session); err == nil {
		t.Error("an ended session is still there")
	}
}

func TestVariablesAreFetchedOnePageAtATime(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	if _, err := f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(3)}); err != nil {
		t.Fatal(err)
	}
	started := f.start(t, command)
	f.until(t, proto.DebugStopped)
	s, _ := f.g.session(started.Session)
	ctx := context.Background()
	scopes, err := s.scopes(ctx, 1)
	if err != nil || len(scopes.Scopes) != 1 {
		t.Fatalf("scopes %+v %v", scopes, err)
	}
	locals, err := s.variables(ctx, proto.DebugVariablesParams{Ref: scopes.Scopes[0].Ref})
	if err != nil || len(locals.Variables) != 3 {
		t.Fatalf("locals %+v %v", locals, err)
	}
	items := locals.Variables[1]
	if items.Name != "items" || items.Indexed != 250 || items.Ref == 0 {
		t.Fatalf("items %+v", items)
	}
	page, err := s.variables(ctx, proto.DebugVariablesParams{Ref: items.Ref, Start: 200, Count: 500})
	if err != nil || len(page.Variables) != 50 || page.Variables[0].Name != "[200]" {
		t.Fatalf("a page from 200: %d %v", len(page.Variables), err)
	}
	last := f.terms.adapter.Requests()
	if args := last[len(last)-1].Arguments; args["filter"] != "indexed" || args["count"] != float64(proto.MaxDebugVariables) {
		t.Errorf("asked for %v", args)
	}
}

func TestABreakpointSetWhileRunningReachesTheAdapter(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(2)})
	started := f.start(t, command)
	f.until(t, proto.DebugStopped)
	if _, err := f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(2, 9)}); err != nil {
		t.Fatal(err)
	}
	s, _ := f.g.session(started.Session)
	s.step(context.Background(), "continue", 1)
	if got := f.until(t, proto.DebugStopped); got.Line != 9 {
		t.Fatalf("stopped %+v", got)
	}
}

func TestStopEndsTheSessionAndAStartReplacesOne(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(4)})
	first := f.start(t, command)
	f.until(t, proto.DebugStopped)
	f.terms.adapter = &fakedap.Adapter{Path: f.file, Lines: 20}
	second := f.start(t, command)
	if got := f.until(t, proto.DebugEnded); got.Session != first.Session {
		t.Fatalf("ended %+v", got)
	}
	f.until(t, proto.DebugStopped)
	s, _ := f.g.session(second.Session)
	s.stop()
	if got := f.until(t, proto.DebugEnded); got.Session != second.Session {
		t.Fatalf("ended %+v", got)
	}
	// What the adapter left running in its terminal is ended with each
	// session: js-debug's server takes the next session rather than exit.
	if got := f.terms.endedIn(); !slices.Equal(got, []string{"t1", "t1"}) {
		t.Errorf("the commands ended in %q, want the adapter's terminal for each session", got)
	}
}

// The program debugged gets its configuration's environment.
func TestADebuggedConfigurationGetsItsEnvironment(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.g.d.Runs = fakeRuns{"r1": {ID: "r1", Name: "server", Command: command, Env: []proto.EnvVar{{Name: "PORT", Value: "9000"}}}}
	f.start(t, command)
	f.until(t, proto.DebugRunning)
	f.terms.mu.Lock()
	defer f.terms.mu.Unlock()
	if len(f.terms.envs) != 1 || !slices.Equal(f.terms.envs[0], []string{"PORT=9000"}) {
		t.Errorf("env %q", f.terms.envs)
	}
}

func TestStartRefusesWhatItShouldNotRun(t *testing.T) {
	f := newFixture(t, "go run . | tee out")
	for _, p := range []proto.DebugStartParams{
		{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "r1", Command: "go run ."},           // changed since shown
		{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "r1", Command: "go run . | tee out"}, // not a plain go command
		{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "gone", Command: "go run ."},
	} {
		if _, err := f.g.Start(context.Background(), p); err == nil {
			t.Errorf("%+v was started", p)
		}
	}
	if len(f.terms.typed) != 0 {
		t.Errorf("typed %q", f.terms.typed)
	}
}

func TestAnAdapterThatIsNotUnderTheShellIsRefused(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.g.checkPeer = func(io.ReadWriteCloser, int) error { return io.ErrUnexpectedEOF }
	f.start(t, command)
	if got := f.until(t, proto.DebugEnded); got.Error == "" {
		t.Fatalf("ended %+v", got)
	}
	for _, r := range f.terms.adapter.Requests() {
		t.Errorf("the adapter was sent %s", r.Command)
	}
	if got := f.terms.endedIn(); !slices.Equal(got, []string{"t1"}) {
		t.Errorf("the commands ended in %q, want the refused adapter's terminal", got)
	}
}

func TestWatchesAreEvaluatedInTheWatchContextAndCannotCall(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(3)})
	started := f.start(t, command)
	f.until(t, proto.DebugStopped)
	s, _ := f.g.session(started.Session)
	ctx := context.Background()
	got, err := s.evaluate(ctx, proto.DebugEvaluateParams{Frame: 1, Expression: "  items "})
	if err != nil || got.Name != "items" || got.Indexed != 250 || got.Ref == 0 {
		t.Fatalf("items: %+v, %v", got, err)
	}
	if _, err := s.evaluate(ctx, proto.DebugEvaluateParams{Frame: 1, Expression: "nope"}); err == nil {
		t.Error("an unknown name had a value")
	}
	for _, expr := range []string{"call f()", "CALL f()", "call", "dlv config", "Dlv help", "", strings.Repeat("x", proto.MaxDebugExpression+1)} {
		if _, err := s.evaluate(ctx, proto.DebugEvaluateParams{Frame: 1, Expression: expr}); err == nil {
			t.Errorf("%q was evaluated", expr)
		}
	}
	for _, expr := range []string{"caller", "dlvx", "calls[0]"} {
		if err := watchable(expr); err != nil {
			t.Errorf("%q was refused: %v", expr, err)
		}
	}
	evaluated := 0
	for _, r := range f.terms.adapter.Requests() {
		if r.Command == "evaluate" {
			evaluated++
			if r.Arguments["context"] != "watch" {
				t.Errorf("evaluated in %v", r.Arguments["context"])
			}
		}
	}
	if evaluated != 2 {
		t.Errorf("the adapter was asked %d times", evaluated)
	}
}

// Pause stops the program by the thread named, or else by its first.
// A stopped program's variable is set to a value the adapter takes, which
// the variables and watches show after; a value that would call a function
// never reaches the adapter.
func TestAVariableIsSetToAValue(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(3)})
	started := f.start(t, command)
	f.until(t, proto.DebugStopped)
	s, _ := f.g.session(started.Session)
	ctx := context.Background()
	scopes, err := s.scopes(ctx, 1)
	if err != nil || len(scopes.Scopes) == 0 {
		t.Fatal(scopes, err)
	}
	locals := scopes.Scopes[0].Ref
	got, err := s.setVariable(ctx, proto.DebugSetVariableParams{Ref: locals, Name: "n", Value: " 42 "})
	if err != nil || got.Value != "42" || got.Type != "int" {
		t.Fatalf("set: %+v, %v", got, err)
	}
	if v, err := s.evaluate(ctx, proto.DebugEvaluateParams{Frame: 1, Expression: "n"}); err != nil || v.Value != "42" {
		t.Errorf("n is %+v, %v", v, err)
	}
	if _, err := s.setVariable(ctx, proto.DebugSetVariableParams{Ref: locals, Name: "n", Value: "word"}); err == nil {
		t.Error("the adapter's refusal was not passed on")
	}
	before := len(f.terms.adapter.Requests())
	for _, value := range []string{"call f()", "dlv config", ""} {
		if _, err := s.setVariable(ctx, proto.DebugSetVariableParams{Ref: locals, Name: "n", Value: value}); err == nil {
			t.Errorf("set n to %q", value)
		}
	}
	if len(f.terms.adapter.Requests()) != before {
		t.Error("a refused value reached the adapter")
	}
}

func TestPauseStopsTheRunningProgram(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(3)})
	started := f.start(t, command)
	f.until(t, proto.DebugStopped)
	s, _ := f.g.session(started.Session)
	ctx := context.Background()
	threads, err := s.threads(ctx)
	if want := []proto.DebugThread{{ID: 1, Name: "main"}, {ID: 2, Name: "worker"}}; err != nil || !reflect.DeepEqual(threads.Threads, want) {
		t.Fatalf("threads %+v, %v", threads, err)
	}
	if err := s.pause(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if got := f.until(t, proto.DebugStopped); got.Reason != "pause" || got.Thread != 2 {
		t.Fatalf("stopped %+v", got)
	}
	if err := s.pause(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if got := f.until(t, proto.DebugStopped); got.Thread != 1 {
		t.Fatalf("with no thread named, stopped %+v", got)
	}
}

// A line the adapter cannot place is shown as such while the session runs,
// and one it moves is moved in the store.
func TestUnplacedAndMovedBreakpoints(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.terms.adapter.Moves = map[int]int{4: 5}
	f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(4, 30)})
	started := f.start(t, command)
	if got := f.until(t, proto.DebugStopped); got.Line != 5 {
		t.Fatalf("stopped %+v", got)
	}
	want := proto.DebugBreakpoints{Files: []proto.DebugFileBreakpoints{{Path: "main.go", Breakpoints: at(5, 30), Unplaced: []proto.DebugUnplaced{{Line: 30, Message: "no code at this line"}}}}}
	if got := f.g.Breakpoints("p"); !reflect.DeepEqual(got, want) {
		t.Fatalf("breakpoints %+v", got)
	}
	s, _ := f.g.session(started.Session)
	s.stop()
	f.until(t, proto.DebugEnded)
	if got := f.g.Breakpoints("p").Files[0]; got.Unplaced != nil {
		t.Errorf("unplaced after the end: %+v", got)
	}
}

// An adapter that places a breakpoint once its code has loaded, as js-debug
// does through a source map, answers it as not yet verified and says later,
// in a breakpoint event, that it is. The window then lists it as placed, and
// a line with no code stays unplaced.
func TestABreakpointPlacedLaterIsListedAsPlaced(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.terms.adapter.BindLate = true
	f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(5, 30)})
	f.start(t, command)
	if got := f.until(t, proto.DebugStopped); got.Line != 5 {
		t.Fatalf("stopped %+v", got)
	}
	want := proto.DebugBreakpoints{Files: []proto.DebugFileBreakpoints{{Path: "main.go", Breakpoints: at(5, 30), Unplaced: []proto.DebugUnplaced{{Line: 30, Message: "no code at this line"}}}}}
	if got := f.g.Breakpoints("p"); !reflect.DeepEqual(got, want) {
		t.Errorf("breakpoints %+v", got)
	}
}

// quickDelve is Delve with a launch limit short enough for a test.
type quickDelve struct{ delve }

func (quickDelve) LaunchWithin() time.Duration { return 100 * time.Millisecond }

// An adapter that answers initialize and then never the launch ends the
// session at its adapter's launch limit, and says so in words. js-debug,
// which builds nothing first, has a much shorter limit than Delve.
func TestALaunchThatIsNeverAnsweredEndsAtTheAdaptersLimit(t *testing.T) {
	f := newFixture(t, "go run .")
	f.terms.adapter.NoLaunch = true
	adapter := quickDelve{delve{GoLaunch{Mode: "debug", Program: "."}}}
	if _, err := f.g.launch(target{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Title: "Debug", Adapter: fixed(adapter)}); err != nil {
		t.Fatal(err)
	}
	got := f.until(t, proto.DebugEnded)
	if !strings.Contains(got.Error, "did not start the program within") || strings.Contains(got.Error, "context") {
		t.Errorf("ended with %q", got.Error)
	}
	if j := (jsDebug{}).LaunchWithin(); j >= (delve{}).LaunchWithin() {
		t.Errorf("js-debug waits %s for a launch, as long as Delve's build", j)
	}
}

// A condition and a hit count go to the adapter, which stops only when they
// hold; a condition it cannot parse is listed with its reason.
func TestConditionsAndHitCounts(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.terms.adapter.Repeat = 3
	ctx := context.Background()
	bps := []proto.DebugBreakpoint{{Line: 3, Condition: "false"}, {Line: 5, Hits: "2"}, {Line: 7, Condition: "nope"}}
	if _, err := f.g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: bps}); err != nil {
		t.Fatal(err)
	}
	started := f.start(t, command)
	if got := f.until(t, proto.DebugStopped); got.Line != 5 {
		t.Fatalf("stopped %+v", got)
	}
	file := f.g.Breakpoints("p").Files[0]
	if want := []proto.DebugUnplaced{{Line: 7, Message: "could not parse the condition"}}; !reflect.DeepEqual(file.Unplaced, want) {
		t.Errorf("unplaced %+v", file.Unplaced)
	}
	var sent []any
	for _, r := range f.terms.adapter.Requests() {
		if r.Command == "setBreakpoints" {
			sent = r.Arguments["breakpoints"].([]any)
		}
	}
	if want := []any{
		map[string]any{"line": 3.0, "condition": "false"},
		map[string]any{"line": 5.0, "hitCondition": "2"},
		map[string]any{"line": 7.0, "condition": "nope"},
	}; !reflect.DeepEqual(sent, want) {
		t.Errorf("sent %v", sent)
	}
	s, _ := f.g.session(started.Session)
	if err := s.step(ctx, "continue", 1); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.DebugEnded)
}

// A logpoint stops nowhere: its message goes to the terminal, with only text
// and line breaks.
func TestLogpointsWriteToTheTerminal(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	bps := []proto.DebugBreakpoint{{Line: 4, Log: "n is {n}"}, {Line: 6, Log: "a\x1b]52;c;eA==\x07b"}}
	if _, err := f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: bps}); err != nil {
		t.Fatal(err)
	}
	f.start(t, command)
	f.until(t, proto.DebugEnded)
	f.terms.mu.Lock()
	defer f.terms.mu.Unlock()
	if want := []string{"n is 3\r\n", "a]52;c;eA==b\r\n"}; !reflect.DeepEqual(f.terms.printed, want) {
		t.Errorf("printed %q", f.terms.printed)
	}
}

// Run to cursor stops at the line through a breakpoint that is gone again at
// the stop; a line with no code is refused and changes nothing.
func TestRunToALine(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	ctx := context.Background()
	f.g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(3)})
	started := f.start(t, command)
	f.until(t, proto.DebugStopped)
	s, _ := f.g.session(started.Session)
	lastSent := func() []any {
		var sent []any
		for _, r := range f.terms.adapter.Requests() {
			if r.Command == "setBreakpoints" {
				sent = r.Arguments["breakpoints"].([]any)
			}
		}
		return sent
	}
	if err := s.runTo(ctx, proto.DebugRunToParams{Thread: 1, Path: "main.go", Line: 50}); err == nil {
		t.Error("ran to a line with no code")
	}
	if got := len(lastSent()); got != 1 {
		t.Errorf("after a refused run, the adapter has %d breakpoints", got)
	}
	if err := s.runTo(ctx, proto.DebugRunToParams{Thread: 1, Path: "../x.go", Line: 2}); err == nil {
		t.Error("ran to a file outside the checkout")
	}
	if err := s.runTo(ctx, proto.DebugRunToParams{Thread: 1, Path: "main.go", Line: 8}); err != nil {
		t.Fatal(err)
	}
	if got := f.until(t, proto.DebugStopped); got.Line != 8 {
		t.Fatalf("ran to %+v", got)
	}
	if want := []any{map[string]any{"line": 3.0}}; !reflect.DeepEqual(lastSent(), want) {
		t.Errorf("after the stop the adapter has %v", lastSent())
	}
	if got := f.g.Breakpoints("p").Files[0].Breakpoints; !reflect.DeepEqual(got, at(3)) {
		t.Errorf("the store has %v", got)
	}
}

// One test from the editor is debugged as dlv test in its folder, with a -run
// for it alone; a name that is not a test function is refused.
func TestDebuggingOneTest(t *testing.T) {
	f := newFixture(t, "go test ./...")
	ctx := context.Background()
	for _, name := range []string{"helper", "TestX$|.*", ""} {
		if _, err := f.g.StartTest(ctx, proto.DebugStartTestParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Dir: "pkg", Test: name}); err == nil {
			t.Errorf("%q was debugged", name)
		}
	}
	if _, err := f.g.StartTest(ctx, proto.DebugStartTestParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Dir: "pkg", Test: "TestParse", Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.DebugEnded)
	var launch map[string]any
	for _, r := range f.terms.adapter.Requests() {
		if r.Command == "launch" {
			launch = r.Arguments
		}
	}
	if launch["mode"] != "test" || launch["program"] != "." || launch["cwd"] != filepath.Join(f.dir, "pkg") || !reflect.DeepEqual(launch["args"], []any{"-test.run", "^TestParse$"}) {
		t.Errorf("launched with %v", launch)
	}
}

// Sessions started together, as a double click on Debug, leave one session:
// each start ends the one before. Both starting at once left the first
// running with its program and adapter, out of the project's status, where
// the next start did not end it.
func TestSessionsStartedTogetherLeaveOne(t *testing.T) {
	command := "go run -tags dev ./cmd/server -port 8080"
	f := newFixture(t, command)
	// The second start stops the first, perhaps before its adapter dialled in.
	f.terms.endsEarly = true
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = f.g.Start(context.Background(), proto.DebugStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "r1", Command: command, Cols: 80, Rows: 24})
		}()
	}
	wg.Wait()
	f.g.mu.Lock()
	defer f.g.mu.Unlock()
	live := 0
	for _, s := range f.g.sessions {
		s.mu.Lock()
		if !s.ended {
			live++
		}
		s.mu.Unlock()
	}
	if live != 1 {
		t.Fatalf("%d sessions running after two started together, want 1", live)
	}
}

// An adapter that crashes, dropping its connection with no terminated event,
// ends the session saying so, and not as a program that ended. A session the
// user stops ends with no error.
func TestACrashedAdapterEndsTheSessionSayingSo(t *testing.T) {
	command := "go run -tags dev ./cmd/server -port 8080"
	f := newFixture(t, command)
	if _, err := f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(5)}); err != nil {
		t.Fatal(err)
	}
	f.terms.adapter.CrashOn = "next"
	started := f.start(t, command)
	f.until(t, proto.DebugStopped)
	s, err := f.g.session(started.Session)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.step(context.Background(), "next", 1)
	end := f.until(t, proto.DebugEnded)
	if end.Error != "the debugger stopped unexpectedly" {
		t.Fatalf("ended %+v", end)
	}

	g := newFixture(t, command)
	if _, err := g.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(5)}); err != nil {
		t.Fatal(err)
	}
	stopped := g.start(t, command)
	g.until(t, proto.DebugStopped)
	s, err = g.g.session(stopped.Session)
	if err != nil {
		t.Fatal(err)
	}
	s.stop()
	if end := g.until(t, proto.DebugEnded); end.Error != "" {
		t.Fatalf("a session the user stopped ended with %q", end.Error)
	}
}

// A project that is gone takes its last state with it, once it has no
// session; the host kept one for every project it ever debugged.
func TestAForgottenProjectTakesItsState(t *testing.T) {
	command := "go run ."
	f := newFixture(t, command)
	f.g.SetBreakpoints(context.Background(), proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(4)})
	started := f.start(t, command)
	f.until(t, proto.DebugStopped)
	f.g.Forget(func(string) bool { return false })
	if f.g.Status("p").Session != started.Session {
		t.Fatal("the state of a session still going was dropped")
	}
	s, _ := f.g.session(started.Session)
	s.stop()
	f.until(t, proto.DebugEnded)
	f.g.Forget(func(id string) bool { return id == "p" })
	if f.g.Status("p").Session == "" {
		t.Fatal("a project still kept lost its state")
	}
	f.g.Forget(func(string) bool { return false })
	if got := f.g.Status("p"); got.Session != "" {
		t.Errorf("kept %+v", got)
	}
}

// lateConn passes on what is written to it in order, each write held back
// a moment while late is set. A write returns at once, so the writer goes on
// as if the bytes had gone.
type lateConn struct {
	io.ReadWriteCloser
	late *atomic.Bool
	out  chan []byte
	done chan struct{}
	once sync.Once
}

const lateBy = 200 * time.Millisecond

func lateWriter(c io.ReadWriteCloser, late *atomic.Bool) io.ReadWriteCloser {
	l := &lateConn{ReadWriteCloser: c, late: late, out: make(chan []byte, 256), done: make(chan struct{})}
	go func() {
		for {
			select {
			case b := <-l.out:
				if l.late.Load() {
					time.Sleep(lateBy)
				}
				if _, err := c.Write(b); err != nil {
					return
				}
			case <-l.done:
				return
			}
		}
	}()
	return l
}

func (l *lateConn) Write(b []byte) (int, error) {
	select {
	case l.out <- bytes.Clone(b):
		return len(b), nil
	case <-l.done:
		return 0, io.ErrClosedPipe
	}
}

func (l *lateConn) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.ReadWriteCloser.Close()
}

// Two steps at once, from two windows or a key held, both found the program
// stopped. One moved it on; the adapter refused the other as the program ran,
// and that one put back the stop the program had passed, so the windows
// showed it stopped while it ran. A step now finds the state and moves the
// program on in one: the second finds it running and has nothing to put back.
func TestOfTwoStepsAtOnceOnlyTheOneThatMovedTheProgramPutsItBack(t *testing.T) {
	g := New(Deps{Broadcast: func(string, any) {}})
	stop := proto.DebugState{Session: "s", ProjectID: "p", State: proto.DebugStopped, Reason: "breakpoint", Path: "main.go", Line: 3}
	s := &session{g: g, state: stop}
	first, movedFirst := s.resumed()
	second, movedSecond := s.resumed()
	if first.State != proto.DebugStopped || movedFirst == 0 || second.State != proto.DebugRunning || movedSecond != 0 {
		t.Fatalf("the steps found %s (moved %d) and %s (moved %d)", first.State, movedFirst, second.State, movedSecond)
	}
	s.restore(second, movedSecond) // refused: the program ran
	if got := s.current(); got.State != proto.DebugRunning {
		t.Fatalf("after the second step was refused: %+v", got)
	}
	s.restore(first, movedFirst) // refused too: nothing moved it
	if got := s.current(); got != stop {
		t.Fatalf("after the first step was refused: %+v, want %+v", got, stop)
	}
}
