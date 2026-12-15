package debug

import (
	"context"
	"fmt"
	"io"
	"log"
	"maps"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/jscmd"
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
	// EndCommand ends what runs in a terminal of the project, leaving its
	// shell and output.
	EndCommand(project, id string)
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
	// JSDebug is what starts js-debug's server, as FindJSDebug finds it.
	JSDebug   func() ([]string, error)
	Broadcast func(event string, data any)
	Log       *log.Logger
}

// Debugger runs debug sessions, one a project at a time.
type Debugger struct {
	d Deps
	// launching is held while a session is started, from ending the one
	// before to listing the new one, so two started together cannot both end
	// the same session and leave one of theirs running unlisted.
	launching sync.Mutex
	// checkPeer checks the program at the other end of a connection to the
	// adapter runs under the terminal's shell: the tests' own in tests.
	checkPeer func(conn io.ReadWriteCloser, root int) error

	mu        sync.Mutex
	sessions  map[string]*session // by id
	byProject map[string]*session
	// status is each project's latest session state in full, ended ones too,
	// for debug.status.
	status map[string]proto.DebugState
}

// Forget drops the last state of projects that are gone, those known says
// no to, once they have no session.
func (g *Debugger) Forget(known func(project string) bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.DeleteFunc(g.status, func(project string, _ proto.DebugState) bool {
		return !known(project) && g.byProject[project] == nil
	})
}

// New returns a debugger with no sessions.
func New(d Deps) *Debugger {
	if d.Log == nil {
		d.Log = log.Default()
	}
	return &Debugger{d: d, checkPeer: checkPeer, sessions: map[string]*session{}, byProject: map[string]*session{}, status: map[string]proto.DebugState{}}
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
	adapter, err := g.adapterFor(r.Command)
	if err != nil {
		return proto.DebugStarted{}, err
	}
	started, err := g.launch(target{CheckoutParams: p.CheckoutParams, Folder: r.Folder, Title: "Debug: " + r.Name, Run: r.ID, Adapter: fixed(adapter), Cols: p.Cols, Rows: p.Rows, Replace: p.Replace, Config: &r})
	if err == nil {
		g.d.Record(ctx, "debug start", r.Name+": "+r.Command)
	}
	return started, err
}

// adapterFor is the adapter that debugs a run configuration's command: Delve
// for go run and go test, and js-debug for a Node.js program.
func (g *Debugger) adapterFor(command string) (Adapter, error) {
	l, err := ParseGo(command)
	if err == nil {
		return delve{l}, nil
	}
	if first, _, _ := strings.Cut(strings.TrimSpace(command), " "); first == "go" {
		return nil, api.Errorf(proto.CodeInvalid, "%s", err)
	}
	n, err := ParseNode(command)
	if err != nil {
		return nil, api.Errorf(proto.CodeInvalid, "only go run, go test or a node, npm, npx, pnpm, yarn, tsx or ts-node command can be debugged")
	}
	return g.jsDebug(n)
}

// jsDebug is js-debug launching l, once it is found.
func (g *Debugger) jsDebug(l NodeLaunch) (Adapter, error) {
	if g.d.JSDebug == nil {
		return nil, api.Errorf(proto.CodeUnavailable, "this host does not debug Node.js programs")
	}
	start, err := g.d.JSDebug()
	if err != nil {
		return nil, err
	}
	return jsDebug{start: start, launch: l}, nil
}

// Adapters says which adapters the host found.
func (g *Debugger) Adapters() proto.DebugAdapters {
	if g.d.JSDebug == nil {
		return proto.DebugAdapters{}
	}
	start, err := g.d.JSDebug()
	if err != nil {
		return proto.DebugAdapters{NoJSDebug: err.Error()}
	}
	return proto.DebugAdapters{JSDebug: strings.Join(start, " ")}
}

// fixed is an adapter that does not depend on the folder the program runs in.
func fixed(a Adapter) func(dir, at string) (Adapter, error) {
	return func(string, string) (Adapter, error) { return a, nil }
}

// testName is a top-level test function's name.
var testName = regexp.MustCompile(`^(Test|Fuzz|Example)[\p{L}\p{N}_]*$`)

// StartTest debugs one test: a Go test function of the package in a folder
// of the checkout, or a test of a JavaScript or TypeScript file run by a run
// configuration.
func (g *Debugger) StartTest(ctx context.Context, p proto.DebugStartTestParams) (proto.DebugStarted, error) {
	if p.ID != "" {
		return g.startJSTest(ctx, p)
	}
	if !testName.MatchString(p.Test) {
		return proto.DebugStarted{}, api.Errorf(proto.CodeInvalid, "name a test function, such as TestParse")
	}
	launch := GoLaunch{Mode: "test", Program: ".", Args: []string{"-test.run", "^" + p.Test + "$"}}
	started, err := g.launch(target{CheckoutParams: p.CheckoutParams, Folder: p.Dir, Title: "Debug: " + p.Test, Adapter: fixed(delve{launch}), Cols: p.Cols, Rows: p.Rows, Replace: p.Replace})
	if err == nil {
		g.d.Record(ctx, "debug start", p.Test+" in "+p.Dir)
	}
	return started, err
}

// startJSTest debugs one test of a file under js-debug, run as the node
// --test or vitest run configuration runs it, picked by its full name.
func (g *Debugger) startJSTest(ctx context.Context, p proto.DebugStartTestParams) (proto.DebugStarted, error) {
	r, err := g.d.Runs.Get(p.ProjectID, p.ID)
	if err != nil {
		return proto.DebugStarted{}, err
	}
	c, err := jscmd.Parse(r.Command)
	if err != nil {
		return proto.DebugStarted{}, api.Errorf(proto.CodeInvalid, "debug a test with a node --test or vitest run configuration")
	}
	if err := checkTestName(p.Name); err != nil {
		return proto.DebugStarted{}, err
	}
	file, err := files.Clean(p.File)
	if err != nil || file == "" || file == "." {
		return proto.DebugStarted{}, api.Errorf(proto.CodeInvalid, "debug a test of a file in the folder")
	}
	pattern := jscmd.NamePattern([][]string{p.Name})
	pick := func(dir, at string) (Adapter, error) {
		rel, err := filepath.Rel(at, filepath.Join(dir, file))
		// A file is an argument of its own: one that reads as an option is refused.
		if rel = filepath.ToSlash(rel); err != nil || strings.HasPrefix(rel, "-") {
			return nil, api.Errorf(proto.CodeInvalid, "debug a test of a file in the folder")
		}
		l := NodeLaunch{Program: "node", Args: jscmd.NodeDebugArgs(c, []string{rel}, pattern)}
		if c.Kind == jscmd.Vitest {
			script, err := jscmd.VitestScript(dir, at)
			if err != nil {
				return nil, err
			}
			l.Args = append([]string{script}, jscmd.VitestDebugArgs(c, []string{rel}, pattern)...)
		}
		return g.jsDebug(l)
	}
	name := strings.Join(p.Name, " > ")
	started, err := g.launch(target{CheckoutParams: p.CheckoutParams, Folder: r.Folder, Title: "Debug: " + name, Adapter: pick, Cols: p.Cols, Rows: p.Rows, Replace: p.Replace, Config: &r})
	if err == nil {
		g.d.Record(ctx, "debug start", name+" in "+file)
	}
	return started, err
}

// checkTestName refuses a JavaScript test name that is empty, too long or
// holds a control character.
func checkTestName(name []string) error {
	size := 0
	for _, part := range name {
		size += len(part)
		if part == "" || strings.IndexFunc(part, unicode.IsControl) >= 0 {
			return api.Errorf(proto.CodeInvalid, "name the test to debug")
		}
	}
	switch {
	case len(name) == 0:
		return api.Errorf(proto.CodeInvalid, "name the test to debug")
	case len(name) > proto.MaxDebugTestParts || size > proto.MaxDebugTestName:
		return api.Errorf(proto.CodeTooLarge, "a test's name is at most %d parts and %d bytes", proto.MaxDebugTestParts, proto.MaxDebugTestName)
	}
	return nil
}

// target is what a session debugs: a program in a folder of a checkout, the
// title and size of its terminal, the terminal it replaces, and the run
// configuration it comes from, if one.
type target struct {
	proto.CheckoutParams
	Folder, Title, Run string
	// Adapter is the adapter that debugs the program in the folder at of the
	// checkout dir.
	Adapter    func(dir, at string) (Adapter, error)
	Cols, Rows int
	Replace    string
	// Config is the run configuration, whose environment the program gets.
	Config *proto.RunConfig
}

// launch starts the adapter in a new terminal, ending the project's last
// session, and follows it.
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
	adapter, err := p.Adapter(dir, at)
	if err != nil {
		return proto.DebugStarted{}, err
	}
	g.launching.Lock()
	defer g.launching.Unlock()
	g.stopProject(p.ProjectID)
	link, command, err := adapter.Open()
	if err != nil {
		return proto.DebugStarted{}, fmt.Errorf("could not wait for the debugger: %w", err)
	}
	if p.Replace != "" {
		g.d.Terminals.Close(p.ProjectID, p.Replace)
	}
	t, pid, err := g.d.Terminals.Launch(p.ProjectID, at, p.Title, command, env, p.Cols, p.Rows)
	if err != nil {
		link.Close()
		return proto.DebugStarted{}, err
	}
	s := &session{
		g: g, adapter: adapter, link: link, shell: pid, dir: dir, at: at, terminal: t.ID,
		state: proto.DebugState{Session: id.New(8), ProjectID: p.ProjectID, Checkout: p.Checkout, Run: p.Run, State: proto.DebugStarting},
	}
	g.mu.Lock()
	g.sessions[s.state.Session] = s
	g.byProject[p.ProjectID] = s
	g.mu.Unlock()
	g.publish(s.state)
	go s.run()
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
	g.launching.Lock()
	defer g.launching.Unlock()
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
