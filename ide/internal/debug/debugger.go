package debug

import (
	"context"
	"fmt"
	"log"
	"net"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Runs finds a project's run configuration.
type Runs interface {
	Get(project, runID string) (proto.RunConfig, error)
	// Environ is what a configuration adds to the environment it runs in.
	Environ(dir string, r proto.RunConfig) ([]string, error)
}

// Terminals runs the adapter in a shell of the project.
type Terminals interface {
	// Launch starts the user's shell in dir, with env added to the host's
	// environment, titled title, types command into it, and returns the
	// terminal and the shell's process id.
	Launch(project, dir, title, command string, env []string, cols, rows int) (proto.Terminal, int, error)
	Close(project, id string)
	// Print shows text in a terminal of the project, as its output: it is
	// not typed into the shell.
	Print(project, id, text string)
}

// Deps are what the debugger uses.
type Deps struct {
	Runs        Runs
	Breakpoints *Breakpoints
	Resolve     func(proto.CheckoutParams) (string, error)
	Folder      func(dir, p string) (string, error)
	Terminals   Terminals
	Record      func(ctx context.Context, action, target string)
	Broadcast   func(event string, data any)
	Log         *log.Logger
}

// Debugger runs debug sessions, one a project at a time.
type Debugger struct {
	d Deps
	// What the adapter connects to, how the connecting program is checked,
	// and the line typed to start the adapter: the tests' own in tests.
	listen    func() (*endpoint, error)
	checkPeer func(conn net.Conn, root int) error
	command   func(addr string) string

	mu        sync.Mutex
	sessions  map[string]*session // by id
	byProject map[string]*session
	// status is each project's latest session state in full, ended ones too,
	// for debug.status.
	status map[string]proto.DebugState
}

// New returns a debugger with no sessions.
func New(d Deps) *Debugger {
	if d.Log == nil {
		d.Log = log.Default()
	}
	return &Debugger{d: d, listen: listen, checkPeer: checkPeer, command: adapterCommand, sessions: map[string]*session{}, byProject: map[string]*session{}, status: map[string]proto.DebugState{}}
}

// Start debugs a run configuration as the person was shown it. The adapter
// connects and launches the program after Start returns; debug.state says how
// that went.
func (g *Debugger) Start(ctx context.Context, p proto.DebugStartParams) (proto.DebugStarted, error) {
	r, err := g.d.Runs.Get(p.ProjectID, p.ID)
	if err != nil {
		return proto.DebugStarted{}, err
	}
	if r.Command != p.Command {
		return proto.DebugStarted{}, api.Errorf(proto.CodeConflict, "%s has changed since it was shown; check the command and debug it again", r.Name)
	}
	launch, err := ParseGo(r.Command)
	if err != nil {
		return proto.DebugStarted{}, api.Errorf(proto.CodeInvalid, "%s", err.Error())
	}
	started, err := g.launch(target{CheckoutParams: p.CheckoutParams, Folder: r.Folder, Title: "Debug: " + r.Name, Run: r.ID, Launch: launch, Cols: p.Cols, Rows: p.Rows, Replace: p.Replace, Config: &r})
	if err == nil {
		g.d.Record(ctx, "debug start", r.Name+": "+r.Command)
	}
	return started, err
}

// testName is a top-level test function's name.
var testName = regexp.MustCompile(`^(Test|Fuzz|Example)[\p{L}\p{N}_]*$`)

// StartTest debugs one test of the package in a folder of the checkout.
func (g *Debugger) StartTest(ctx context.Context, p proto.DebugStartTestParams) (proto.DebugStarted, error) {
	if !testName.MatchString(p.Test) {
		return proto.DebugStarted{}, api.Errorf(proto.CodeInvalid, "name a test function, such as TestParse")
	}
	launch := GoLaunch{Mode: "test", Program: ".", Args: []string{"-test.run", "^" + p.Test + "$"}}
	started, err := g.launch(target{CheckoutParams: p.CheckoutParams, Folder: p.Dir, Title: "Debug: " + p.Test, Launch: launch, Cols: p.Cols, Rows: p.Rows, Replace: p.Replace})
	if err == nil {
		g.d.Record(ctx, "debug start", p.Test+" in "+p.Dir)
	}
	return started, err
}

// target is what a session debugs: a program in a folder of a checkout, the
// title and size of its terminal, the terminal it replaces, and the run
// configuration it comes from, if one.
type target struct {
	proto.CheckoutParams
	Folder, Title, Run string
	Launch             GoLaunch
	Cols, Rows         int
	Replace            string
	// Config is the run configuration, whose environment the program gets.
	Config *proto.RunConfig
}

// launch starts Delve in a new terminal, ending the project's last session,
// and follows it.
func (g *Debugger) launch(p target) (proto.DebugStarted, error) {
	dir, err := g.d.Resolve(p.CheckoutParams)
	if err != nil {
		return proto.DebugStarted{}, err
	}
	at, err := g.d.Folder(dir, p.Folder)
	if err != nil {
		return proto.DebugStarted{}, err
	}
	var env []string
	if p.Config != nil {
		if env, err = g.d.Runs.Environ(dir, *p.Config); err != nil {
			return proto.DebugStarted{}, err
		}
	}
	g.stopProject(p.ProjectID)
	e, err := g.listen()
	if err != nil {
		return proto.DebugStarted{}, fmt.Errorf("could not wait for the debugger: %w", err)
	}
	if p.Replace != "" {
		g.d.Terminals.Close(p.ProjectID, p.Replace)
	}
	t, pid, err := g.d.Terminals.Launch(p.ProjectID, at, p.Title, g.command(e.Addr), env, p.Cols, p.Rows)
	if err != nil {
		e.close()
		return proto.DebugStarted{}, err
	}
	s := &session{
		g: g, endpoint: e, dir: dir, at: at, terminal: t.ID, initialized: make(chan struct{}),
		state: proto.DebugState{Session: id.New(8), ProjectID: p.ProjectID, Checkout: p.Checkout, Run: p.Run, State: proto.DebugStarting},
	}
	g.mu.Lock()
	g.sessions[s.state.Session] = s
	g.byProject[p.ProjectID] = s
	g.mu.Unlock()
	g.publish(s.state)
	go s.run(pid, p.Launch)
	return proto.DebugStarted{Session: s.state.Session, Terminal: t}, nil
}

// publish keeps a session's state for debug.status and tells every window
// it changed. Events reach Watch connections too, so the event leaves out
// where the program is, why it stopped and how it ended.
func (g *Debugger) publish(s proto.DebugState) {
	g.mu.Lock()
	if old, ok := g.status[s.ProjectID]; !ok || old.Session == s.Session || s.State == proto.DebugStarting {
		g.status[s.ProjectID] = s
	}
	g.mu.Unlock()
	g.d.Broadcast("debug.state", proto.DebugState{Session: s.Session, ProjectID: s.ProjectID, Run: s.Run, State: s.State})
}

// Status is the project's latest session state in full, if it has had one.
func (g *Debugger) Status(project string) proto.DebugState {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.status[project]
}

// stopProject ends the project's session, if it has one.
func (g *Debugger) stopProject(project string) {
	g.mu.Lock()
	s := g.byProject[project]
	g.mu.Unlock()
	if s != nil {
		s.stop()
	}
}

// session is a running session by id.
func (g *Debugger) session(id string) (*session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := g.sessions[id]; s != nil {
		return s, nil
	}
	return nil, api.Errorf(proto.CodeNotFound, "that debug session has ended")
}

// forget drops an ended session.
func (g *Debugger) forget(s *session) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.sessions, s.state.Session)
	if g.byProject[s.state.ProjectID] == s {
		delete(g.byProject, s.state.ProjectID)
	}
}

// SetBreakpoints keeps a file's breakpoints, and hands them to the project's
// session if one runs.
func (g *Debugger) SetBreakpoints(ctx context.Context, p proto.DebugSetBreakpointsParams) (proto.DebugBreakpoints, error) {
	if _, err := g.d.Resolve(proto.CheckoutParams{ProjectID: p.ProjectID}); err != nil {
		return proto.DebugBreakpoints{}, err
	}
	bps, err := g.d.Breakpoints.Set(p.ProjectID, p.Path, p.Breakpoints)
	if err != nil {
		return proto.DebugBreakpoints{}, err
	}
	g.mu.Lock()
	s := g.byProject[p.ProjectID]
	g.mu.Unlock()
	if s != nil {
		if _, err := s.setBreakpoints(ctx, p.Path, bps); err != nil {
			g.d.Log.Printf("debug: breakpoints of %s: %v", p.Path, err)
		}
	}
	g.d.Broadcast("debug.breakpointsChanged", proto.ProjectParams{ProjectID: p.ProjectID})
	return g.Breakpoints(p.ProjectID), nil
}

// Breakpoints is the project's breakpoints, with those its running session
// could not place.
func (g *Debugger) Breakpoints(project string) proto.DebugBreakpoints {
	g.mu.Lock()
	s := g.byProject[project]
	g.mu.Unlock()
	var unplaced map[string][]proto.DebugUnplaced
	if s != nil {
		unplaced = s.unplacedLines()
	}
	return listed(g.d.Breakpoints.Of(project), unplaced)
}

// Close ends every session, as the host stops.
func (g *Debugger) Close() {
	g.mu.Lock()
	all := make([]*session, 0, len(g.sessions))
	for _, s := range g.sessions {
		all = append(all, s)
	}
	g.mu.Unlock()
	for _, s := range all {
		s.stop()
	}
}

// relative is path as the API names it: relative to the checkout with forward
// slashes, or "" for a file outside it.
func relative(dir, path string) string {
	if path == "" {
		return ""
	}
	rel, err := filepath.Rel(dir, filepath.Clean(filepath.FromSlash(path)))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}
