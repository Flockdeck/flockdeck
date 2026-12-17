package debug

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

const (
	// askWithin is how long any other request may take.
	askWithin = 30 * time.Second
)

// session is one run of a program under an adapter.
type session struct {
	g        *Debugger
	adapter  Adapter
	link     Link
	shell    int    // the process the adapter must run under
	dir, at  string // the checkout, and the folder the program runs in
	terminal string // the terminal the adapter and program run in

	mu sync.Mutex
	// parent is the launch's connection, once made.
	parent *proc
	// procs are the connections the program is debugged through: the
	// parent's, or each child session's.
	procs []*proc
	// children counts the child sessions asked for.
	children int
	// active is the connection the program last stopped in.
	active *proc
	state  proto.DebugState
	stops  int // counts stops and resumes, so a late stop does not win
	ended  bool
	exit   *int
	// terminated is set when the adapter said the session is over, and
	// stopping when the user or a new start ends it: without either, a
	// connection that closes is an adapter that crashed.
	terminated, stopping bool
	// unplaced is, by path, the breakpoints the adapter did not take.
	unplaced map[string][]proto.DebugUnplaced
	// placedAs is, for each connection, the file and line of each
	// breakpoint id the adapter gave, for its later breakpoint events.
	placedAs map[*client]map[int]placedLine
	// runningTo is the file whose breakpoints have one added by runTo, and
	// the connection they were set in.
	runningTo string
	runningOn *proc
}

// maxChildren is the most child sessions one session takes.
const maxChildren = 32

// proc is one connection to the adapter: the launch's own, or a child
// session's. Its n is put above idBits of each thread, frame and variable id
// the window is given, so that the ids of two child sessions do not meet.
type proc struct {
	n           int
	c           *client
	initialized chan struct{}
	initOnce    sync.Once
	// followed is closed once follow has handled the last of c's events.
	followed chan struct{}
}

func newProc(n int, c *client) *proc {
	return &proc{n: n, c: c, initialized: make(chan struct{}), followed: make(chan struct{})}
}

const idBits = 32

// id is a thread or frame id of this connection as the window knows it. 0 is
// an id like any other here: js-debug numbers its frames from 0.
func (p *proc) id(id int) int { return p.n<<idBits | id }

// ref is a variables reference of this connection as the window knows it.
// No reference, 0, stays 0.
func (p *proc) ref(id int) int {
	if id <= 0 {
		return 0
	}
	return p.n<<idBits | id
}

func (p *proc) init() { p.initOnce.Do(func() { close(p.initialized) }) }

// connect makes the next connection to the adapter and checks the program at
// its other end runs under the terminal's shell.
func (s *session) connect() (io.ReadWriteCloser, error) {
	conn, err := s.link.Connect()
	if err != nil {
		return nil, err
	}
	if err := s.g.checkPeer(conn, s.shell); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// run connects to the adapter, launches the program with the project's
// breakpoints, and follows its events until it ends.
func (s *session) run() {
	defer guard.Recover("a debug session")
	conn, err := s.connect()
	if err != nil {
		s.end(err)
		return
	}
	var children func(json.RawMessage) bool
	if s.adapter.Children() {
		children = s.child
	}
	p := newProc(0, newClient(conn, children))
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		p.c.close(nil)
		return
	}
	s.parent = p
	if !s.adapter.Children() {
		s.procs = []*proc{p}
	}
	s.mu.Unlock()
	go s.follow(p)
	if err := s.start(p, "launch", s.adapter.Launch(s.dir, s.at), !s.adapter.Children()); err != nil {
		// The program can end before the launch is through: the adapter
		// said so, or the session is stopping, and stop ends it as it
		// should, after the child sessions' last words.
		s.mu.Lock()
		over := s.terminated || s.stopping
		s.mu.Unlock()
		if !over {
			s.end(err)
		}
		return
	}
	s.mu.Lock()
	if s.state.State == proto.DebugStarting {
		s.state.State = proto.DebugRunning
		s.mu.Unlock()
		s.g.publish(s.current())
		return
	}
	s.mu.Unlock()
}

// child takes a child session the adapter asks for, as a startDebugging
// request carries it, and says whether it was taken. It connects and
// launches the child after answering.
func (s *session) child(raw json.RawMessage) bool {
	var req struct {
		Request       string          `json:"request"`
		Configuration json.RawMessage `json:"configuration"`
	}
	if json.Unmarshal(raw, &req) != nil || (req.Request != "launch" && req.Request != "attach") || len(req.Configuration) == 0 {
		return false
	}
	s.mu.Lock()
	if s.ended || s.children >= maxChildren {
		s.mu.Unlock()
		return false
	}
	s.children++
	n := s.children
	s.mu.Unlock()
	go func() {
		defer guard.Recover("a debugger's child session")
		conn, err := s.connect()
		if err != nil {
			s.g.d.Log.Printf("debug: a child session: %v", err)
			return
		}
		p := newProc(n, newClient(conn, s.child))
		s.mu.Lock()
		if s.ended {
			s.mu.Unlock()
			p.c.close(nil)
			return
		}
		s.procs = append(s.procs, p)
		s.mu.Unlock()
		go s.follow(p)
		if err := s.start(p, req.Request, req.Configuration, true); err != nil {
			s.g.d.Log.Printf("debug: a child session: %v", err)
			p.c.close(nil)
		}
	}()
	return true
}

// start introduces the host on a connection and sends command with args:
// the breakpoints go in once the adapter says it is initialized, if asked,
// then configurationDone.
func (s *session) start(p *proc, command string, args any, breakpoints bool) error {
	c := p.c
	ctx, cancel := context.WithTimeout(context.Background(), askWithin)
	defer cancel()
	init := map[string]any{"clientID": "flockdeck", "clientName": "Flockdeck", "adapterID": s.adapter.ID(), "linesStartAt1": true, "columnsStartAt1": true, "pathFormat": "path", "supportsStartDebuggingRequest": s.adapter.Children()}
	if err := c.call(ctx, "initialize", init, nil); err != nil {
		return err
	}
	launched := make(chan error, 1)
	go func() {
		defer guard.Recover("launching a debug session")
		within := s.adapter.LaunchWithin()
		ctx, cancel := context.WithTimeout(context.Background(), within)
		defer cancel()
		err := c.call(ctx, command, args, nil)
		if errors.Is(err, errNoAnswer) {
			err = fmt.Errorf("the debugger did not start the program within %s", plainDuration(within))
		}
		launched <- err
	}()
	// Delve says initialized once the program is built; others before the
	// launch is answered. Breakpoints go in between.
	select {
	case <-p.initialized:
	case err := <-launched:
		if err != nil {
			return err
		}
		launched <- nil
		select {
		case <-p.initialized:
		case <-c.done:
			return c.failure()
		}
	case <-c.done:
		return c.failure()
	}
	if breakpoints {
		told := false
		for path, bps := range s.g.d.Breakpoints.Of(s.state.ProjectID) {
			changed, err := s.sendBreakpoints(ctx, c, path, bps)
			if err != nil {
				s.g.d.Log.Printf("debug: breakpoints of %s: %v", path, err)
			}
			told = told || changed
		}
		if told {
			s.g.d.Broadcast("debug.breakpointsChanged", proto.ProjectParams{ProjectID: s.state.ProjectID})
		}
	}
	if err := c.call(ctx, "configurationDone", map[string]any{}, nil); err != nil {
		return err
	}
	return <-launched
}

// plainDuration is d as a person reads it: "10 minutes", "a minute", or
// as Go writes it otherwise.
func plainDuration(d time.Duration) string {
	switch {
	case d == time.Minute:
		return "a minute"
	case d > time.Minute && d%time.Minute == 0:
		return fmt.Sprintf("%d minutes", d/time.Minute)
	}
	return d.String()
}

// follow handles a connection's events until it ends. The session ends with
// the parent's; a child's ending drops the child.
func (s *session) follow(p *proc) {
	defer guard.Recover("following a debugged program")
	c := p.c
	defer close(p.followed)
	for m := range c.events {
		switch m.Event {
		case "initialized":
			p.init()
		case "stopped":
			var b struct {
				Reason   string `json:"reason"`
				ThreadID int    `json:"threadId"`
			}
			_ = json.Unmarshal(m.Body, &b)
			s.mu.Lock()
			s.stops++
			n := s.stops
			s.mu.Unlock()
			go s.stopped(p, n, b.Reason, b.ThreadID)
		case "continued":
			s.resumed()
		case "output":
			// Delve's program writes to the terminal itself, so what comes
			// here in these categories is from logpoints; js-debug's program
			// output comes here too. The adapter's own notes are left.
			var b struct {
				Category string `json:"category"`
				Output   string `json:"output"`
			}
			_ = json.Unmarshal(m.Body, &b)
			if b.Category == "stdout" || b.Category == "stderr" {
				s.printLog(b.Output)
			}
		case "breakpoint":
			s.breakpointChanged(c, m.Body)
		case "exited":
			var b struct {
				ExitCode int `json:"exitCode"`
			}
			_ = json.Unmarshal(m.Body, &b)
			s.mu.Lock()
			s.exit = &b.ExitCode
			s.mu.Unlock()
		case "terminated":
			if p.n == 0 {
				s.mu.Lock()
				s.terminated = true
				s.mu.Unlock()
				go s.stop()
			} else {
				c.close(nil)
			}
		}
	}
	if p.n != 0 {
		s.drop(p)
		return
	}
	err := c.failure()
	s.mu.Lock()
	over := s.ended || s.stopping
	terminated := s.terminated
	s.mu.Unlock()
	switch {
	case !over && errors.Is(err, errTooLarge):
		s.end(err)
	case !over && !terminated:
		s.end(errAdapterGone)
	default:
		s.end(nil)
	}
}

// drop forgets a child session that has ended.
func (s *session) drop(p *proc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.procs = slices.DeleteFunc(s.procs, func(q *proc) bool { return q == p })
	if s.active == p {
		s.active = nil
	}
	if s.runningOn == p {
		s.runningTo, s.runningOn = "", nil
	}
}

// stopped finds where the thread stopped and says so, unless the program has
// moved on since.
func (s *session) stopped(p *proc, n int, reason string, thread int) {
	defer guard.Recover("a debugged program stopping")
	s.mu.Lock()
	to, on := s.runningTo, s.runningOn
	s.runningTo, s.runningOn = "", nil
	s.mu.Unlock()
	if to != "" {
		s.putBack(on, to)
	}
	ctx, cancel := context.WithTimeout(context.Background(), askWithin)
	defer cancel()
	var top struct {
		StackFrames []stackFrame `json:"stackFrames"`
	}
	_ = p.c.call(ctx, "stackTrace", map[string]any{"threadId": thread, "startFrame": 0, "levels": 1}, &top)
	s.mu.Lock()
	if s.stops != n || s.ended {
		s.mu.Unlock()
		return
	}
	s.active = p
	s.state.State, s.state.Reason, s.state.Thread = proto.DebugStopped, reason, p.id(thread)
	s.state.Path, s.state.Line = "", 0
	if len(top.StackFrames) > 0 {
		f := top.StackFrames[0]
		s.state.Path, s.state.Line = relative(s.dir, f.Source.Path), f.Line
	}
	state := s.state
	s.mu.Unlock()
	s.g.publish(state)
}

// resumed marks the program running again. It says the state before, and
// whether it was this call that moved the program on: the count of stops
// it moved it to, or 0.
func (s *session) resumed() (was proto.DebugState, moved int) {
	s.mu.Lock()
	was = s.state
	if s.ended || s.state.State == proto.DebugRunning {
		s.mu.Unlock()
		return was, 0
	}
	s.stops++
	moved = s.stops
	s.state.State, s.state.Reason, s.state.Thread, s.state.Path, s.state.Line = proto.DebugRunning, "", 0, "", 0
	state := s.state
	s.mu.Unlock()
	s.g.publish(state)
	return was, moved
}

func (s *session) current() proto.DebugState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// end finishes the session once, with why if it failed. A session that ended
// as it should waits first for its child sessions' last events, which hold
// the exit code; only the launch and the parent's connection end a session,
// never a child's, so none of those waits on itself.
func (s *session) end(err error) {
	if err == nil {
		s.childrenFollowed(childrenWait)
	}
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	s.ended = true
	all := slices.Clone(s.procs)
	if s.parent != nil {
		all = append(all, s.parent)
	}
	s.state.State, s.state.Reason, s.state.Thread, s.state.Path, s.state.Line = proto.DebugEnded, "", 0, "", 0
	if err != nil {
		s.state.Error = err.Error()
	}
	s.state.ExitCode = s.exit
	state := s.state
	hadUnplaced := len(s.unplaced) > 0
	s.unplaced = nil
	s.mu.Unlock()
	s.link.Close()
	for _, p := range all {
		p.init()
		p.c.close(nil)
	}
	// The adapter may outlive the session: js-debug's server takes the next
	// session and never exits, and anything the program started that the
	// adapter did not end is left too. Its shell stays, with the output.
	s.g.d.Terminals.EndCommand(s.state.ProjectID, s.terminal)
	s.g.forget(s)
	s.g.publish(state)
	if hadUnplaced {
		s.g.d.Broadcast("debug.breakpointsChanged", proto.ProjectParams{ProjectID: state.ProjectID})
	}
}

// stop ends the program and the session.
func (s *session) stop() {
	defer guard.Recover("stopping a debug session")
	s.mu.Lock()
	p, ended := s.parent, s.ended
	s.stopping = true
	s.mu.Unlock()
	if ended {
		return
	}
	if p != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = p.c.call(ctx, "disconnect", map[string]any{"terminateDebuggee": true}, nil)
		cancel()
	}
	s.end(nil)
}

// childrenWait is how long a session that is ending waits for its child
// sessions' last events.
const childrenWait = 2 * time.Second

// childrenFollowed waits, for up to d, until every child session's events
// have been handled. js-debug says the program's exit code on the child
// session and that the program ended on the parent's, and each connection's
// events are handled on their own: without this the session could end, and
// say so with no exit code, before the child's exited event was read. It
// returns at once once the session has ended.
func (s *session) childrenFollowed(d time.Duration) {
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	var children []*proc
	for _, q := range s.procs {
		if q.n != 0 {
			children = append(children, q)
		}
	}
	s.mu.Unlock()
	timeout := time.After(d)
	for _, q := range children {
		select {
		case <-q.followed:
		case <-timeout:
			return
		}
	}
}

// programs are the connections the program is debugged through, once the
// session has one.
func (s *session) programs() ([]*proc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return nil, api.Errorf(proto.CodeNotFound, "that debug session has ended")
	}
	if len(s.procs) == 0 {
		return nil, api.Errorf(proto.CodeUnavailable, "the debugger is still starting")
	}
	return slices.Clone(s.procs), nil
}

// of is the connection an id the window was given belongs to, and the id as
// that connection knows it.
func (s *session) of(id int) (*proc, int, error) {
	procs, err := s.programs()
	if err != nil {
		return nil, 0, err
	}
	n := id >> idBits
	for _, p := range procs {
		if p.n == n {
			return p, id & (1<<idBits - 1), nil
		}
	}
	return nil, 0, api.Errorf(proto.CodeNotFound, "that part of the program has ended")
}

// stoppedIn is the connection the program last stopped in, or its first.
func (s *session) stoppedIn() (*proc, error) {
	procs, err := s.programs()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil {
		return s.active, nil
	}
	return procs[0], nil
}

func (s *session) ask(ctx context.Context, p *proc, command string, args, body any) error {
	ctx, cancel := context.WithTimeout(ctx, askWithin)
	defer cancel()
	if err := p.c.call(ctx, command, args, body); errors.Is(err, errNoAnswer) {
		return api.Errorf(proto.CodeUnavailable, "%s", err)
	} else if err != nil {
		return api.Errorf(proto.CodeUnavailable, "the debugger: %s", err)
	}
	return nil
}

// step continues or steps a thread; the program is running until it stops
// again. It is marked running first: the adapter can say it stopped again
// before it answers the step.
func (s *session) step(ctx context.Context, command string, thread int) error {
	p, id, err := s.of(thread)
	if err != nil {
		return err
	}
	// Of two steps at once, from two windows or a key held, the one that
	// moved the program on is the one that may put it back. The other was
	// refused as the program ran, and put back a stop it had passed.
	was, moved := s.resumed()
	if err := s.ask(ctx, p, command, map[string]any{"threadId": id}, nil); err != nil {
		s.restore(was, moved)
		return err
	}
	return nil
}

// restore puts back the state before a step the adapter refused, if the step
// moved the program on, to the count of stops moved, and nothing has
// happened since.
func (s *session) restore(was proto.DebugState, moved int) {
	s.mu.Lock()
	if s.ended || moved == 0 || s.stops != moved || was.State != proto.DebugStopped {
		s.mu.Unlock()
		return
	}
	s.stops++
	s.state = was
	s.mu.Unlock()
	s.g.publish(was)
}

// Cuts of what goes to the window: the adapter's own limits are its choice,
// and together these keep an answer far under the channel's 1 MiB.
const (
	maxValue  = 4 << 10
	maxName   = 512
	maxScopes = 16
)

// cut shortens s to at most n bytes, at a character's start.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

type stackFrame struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Source struct {
		Name string `json:"name"`
		Path string `json:"path"`
	} `json:"source"`
}

func (s *session) stack(ctx context.Context, thread int) (proto.DebugStack, error) {
	var b struct {
		StackFrames []stackFrame `json:"stackFrames"`
	}
	p, id, err := s.of(thread)
	if err != nil {
		return proto.DebugStack{}, err
	}
	if err := s.ask(ctx, p, "stackTrace", map[string]any{"threadId": id, "startFrame": 0, "levels": proto.MaxDebugFrames}, &b); err != nil {
		return proto.DebugStack{}, err
	}
	out := proto.DebugStack{Frames: []proto.DebugFrame{}}
	for _, f := range b.StackFrames[:min(len(b.StackFrames), proto.MaxDebugFrames)] {
		frame := proto.DebugFrame{ID: p.id(f.ID), Name: cut(f.Name, maxName), Path: relative(s.dir, f.Source.Path), Line: f.Line, Col: f.Column}
		if frame.Path == "" {
			frame.Source = cut(f.Source.Name, maxName)
		}
		out.Frames = append(out.Frames, frame)
	}
	return out, nil
}

func (s *session) scopes(ctx context.Context, frame int) (proto.DebugScopes, error) {
	var b struct {
		Scopes []struct {
			Name string `json:"name"`
			Ref  int    `json:"variablesReference"`
		} `json:"scopes"`
	}
	p, id, err := s.of(frame)
	if err != nil {
		return proto.DebugScopes{}, err
	}
	if err := s.ask(ctx, p, "scopes", map[string]any{"frameId": id}, &b); err != nil {
		return proto.DebugScopes{}, err
	}
	out := proto.DebugScopes{Scopes: []proto.DebugScope{}}
	for _, sc := range b.Scopes[:min(len(b.Scopes), maxScopes)] {
		out.Scopes = append(out.Scopes, proto.DebugScope{Name: cut(sc.Name, maxName), Ref: p.ref(sc.Ref)})
	}
	return out, nil
}

// variables is one page of a scope's or variable's children. Only an array or
// slice is paged; asked with a count, its elements come from start.
func (s *session) variables(ctx context.Context, p proto.DebugVariablesParams) (proto.DebugVariables, error) {
	in, ref, err := s.of(p.Ref)
	if err != nil {
		return proto.DebugVariables{}, err
	}
	args := map[string]any{"variablesReference": ref}
	if p.Count > 0 {
		args["filter"], args["start"], args["count"] = "indexed", max(0, p.Start), min(p.Count, proto.MaxDebugVariables)
	}
	var b struct {
		Variables []struct {
			Name    string `json:"name"`
			Value   string `json:"value"`
			Type    string `json:"type"`
			Ref     int    `json:"variablesReference"`
			Indexed int    `json:"indexedVariables"`
		} `json:"variables"`
	}
	if err := s.ask(ctx, in, "variables", args, &b); err != nil {
		return proto.DebugVariables{}, err
	}
	out := proto.DebugVariables{Variables: []proto.DebugVariable{}}
	for _, v := range b.Variables[:min(len(b.Variables), proto.MaxDebugVariables)] {
		out.Variables = append(out.Variables, proto.DebugVariable{Name: cut(v.Name, maxName), Value: cut(v.Value, maxValue), Type: cut(v.Type, maxName), Ref: in.ref(v.Ref), Indexed: v.Indexed})
	}
	return out, nil
}

// setBreakpoints hands a file's breakpoints to the adapter, once it is
// connected, and says whether what the window shows changed.
func (s *session) setBreakpoints(ctx context.Context, path string, bps []proto.DebugBreakpoint) (bool, error) {
	procs, err := s.programs()
	if err != nil {
		return false, nil // they go with the launch
	}
	changed := false
	var errs []error
	for _, p := range procs {
		told, err := s.sendBreakpoints(ctx, p.c, path, bps)
		changed = changed || told
		errs = append(errs, err)
	}
	return changed, errors.Join(errs...)
}

// placed is the adapter's answer for one breakpoint.
type placed struct {
	ID       int    `json:"id"`
	Verified bool   `json:"verified"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
}

// place sets one file's breakpoints in the adapter, which answers for each in
// the order sent.
func (s *session) place(ctx context.Context, c *client, path string, bps []proto.DebugBreakpoint) ([]placed, error) {
	sent := make([]map[string]any, len(bps))
	for i, bp := range bps {
		b := map[string]any{"line": bp.Line}
		for key, v := range map[string]string{"condition": bp.Condition, "hitCondition": bp.Hits, "logMessage": bp.Log} {
			if v != "" {
				b[key] = v
			}
		}
		sent[i] = b
	}
	source := map[string]string{"path": filepath.Join(s.dir, filepath.FromSlash(path))}
	var b struct {
		Breakpoints []placed `json:"breakpoints"`
	}
	if err := c.call(ctx, "setBreakpoints", map[string]any{"source": source, "breakpoints": sent}, &b); err != nil {
		return nil, err
	}
	return b.Breakpoints[:min(len(b.Breakpoints), len(bps))], nil
}

// sendBreakpoints sets one file's breakpoints in the adapter. A line it
// moved, say to the next statement, is moved in the store, and one it did not
// take is noted with its reason. It says whether either changed what the
// window shows.
func (s *session) sendBreakpoints(ctx context.Context, c *client, path string, bps []proto.DebugBreakpoint) (bool, error) {
	answers, err := s.place(ctx, c, path, bps)
	if err != nil {
		return false, err
	}
	var unplaced []proto.DebugUnplaced
	moved := slices.Clone(bps)
	changed := false
	for i, a := range answers {
		switch {
		case !a.Verified:
			unplaced = append(unplaced, proto.DebugUnplaced{Line: bps[i].Line, Message: cut(a.Message, maxName)})
		case a.Line > 0 && a.Line != bps[i].Line:
			moved[i].Line, changed = a.Line, true
		}
	}
	if changed {
		if _, err := s.g.d.Breakpoints.Set(s.state.ProjectID, path, moved); err != nil {
			s.g.d.Log.Printf("debug: moving breakpoints of %s: %v", path, err)
		}
	}
	s.mu.Lock()
	s.rememberIDs(c, path, answers, moved)
	was := s.unplaced[path]
	if s.unplaced == nil {
		s.unplaced = map[string][]proto.DebugUnplaced{}
	}
	if len(unplaced) == 0 {
		delete(s.unplaced, path)
	} else {
		s.unplaced[path] = unplaced
	}
	s.mu.Unlock()
	return changed || !slices.Equal(was, unplaced), nil
}

// placedLine is where a breakpoint the adapter gave an id is kept.
type placedLine struct {
	path string
	line int
}

// rememberIDs keeps the ids the adapter gave a file's breakpoints on c, in
// place of those it gave before. The caller holds s.mu.
func (s *session) rememberIDs(c *client, path string, answers []placed, bps []proto.DebugBreakpoint) {
	if s.placedAs == nil {
		s.placedAs = map[*client]map[int]placedLine{}
	}
	ids := s.placedAs[c]
	if ids == nil {
		ids = map[int]placedLine{}
		s.placedAs[c] = ids
	}
	maps.DeleteFunc(ids, func(_ int, at placedLine) bool { return at.path == path })
	for i, a := range answers {
		if a.ID != 0 {
			ids[a.ID] = placedLine{path: path, line: bps[i].Line}
		}
	}
}

// breakpointChanged takes a breakpoint event: an adapter that places a
// breakpoint later, once the code it is in has loaded, as js-debug does
// through a source map, says so this way. The window is told when that
// changes which lines are unplaced.
func (s *session) breakpointChanged(c *client, body json.RawMessage) {
	var b struct {
		Reason     string `json:"reason"`
		Breakpoint placed `json:"breakpoint"`
	}
	if json.Unmarshal(body, &b) != nil || (b.Reason != "changed" && b.Reason != "new") {
		return
	}
	s.mu.Lock()
	at, ok := s.placedAs[c][b.Breakpoint.ID]
	if !ok || s.ended {
		s.mu.Unlock()
		return
	}
	was := s.unplaced[at.path]
	now := slices.DeleteFunc(slices.Clone(was), func(u proto.DebugUnplaced) bool { return u.Line == at.line })
	if !b.Breakpoint.Verified {
		now = append(now, proto.DebugUnplaced{Line: at.line, Message: cut(b.Breakpoint.Message, maxName)})
		slices.SortFunc(now, func(x, y proto.DebugUnplaced) int { return x.Line - y.Line })
	}
	if len(now) == 0 {
		delete(s.unplaced, at.path)
	} else {
		if s.unplaced == nil {
			s.unplaced = map[string][]proto.DebugUnplaced{}
		}
		s.unplaced[at.path] = now
	}
	project := s.state.ProjectID
	s.mu.Unlock()
	if !slices.Equal(was, now) {
		s.g.d.Broadcast("debug.breakpointsChanged", proto.ProjectParams{ProjectID: project})
	}
}

// unplacedLines is, by path, the breakpoints the adapter did not take.
func (s *session) unplacedLines() map[string][]proto.DebugUnplaced {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]proto.DebugUnplaced{}
	for p, u := range s.unplaced {
		out[p] = slices.Clone(u)
	}
	return out
}

// runTo continues a thread with a breakpoint added at a line, which goes again
// at the next stop or the end, whichever comes first.
func (s *session) runTo(ctx context.Context, p proto.DebugRunToParams) error {
	path, err := files.Clean(p.Path)
	path = filepath.ToSlash(path)
	if err != nil || path == "" || path == "." || p.Line < 1 {
		return api.Errorf(proto.CodeInvalid, "run to a line of a file in the folder")
	}
	on, _, err := s.of(p.Thread)
	if err != nil {
		return err
	}
	if s.current().State != proto.DebugStopped {
		return api.Errorf(proto.CodeConflict, "the program is not stopped")
	}
	bps := s.g.d.Breakpoints.Of(s.state.ProjectID)[path]
	if !slices.ContainsFunc(bps, func(b proto.DebugBreakpoint) bool { return b.Line == p.Line }) {
		with := append(slices.Clone(bps), proto.DebugBreakpoint{Line: p.Line})
		answers, err := s.place(ctx, on.c, path, with)
		if err != nil {
			return api.Errorf(proto.CodeUnavailable, "the debugger: %s", err)
		}
		if a := answers[len(answers)-1:]; len(a) == 0 || !a[0].Verified {
			s.putBack(on, path)
			return api.Errorf(proto.CodeInvalid, "the program cannot stop at line %d", p.Line)
		}
		s.mu.Lock()
		s.runningTo, s.runningOn = path, on
		s.mu.Unlock()
	}
	return s.step(ctx, "continue", p.Thread)
}

// putBack sets a file's breakpoints as kept again on a connection, after a
// run to a line.
func (s *session) putBack(on *proc, path string) {
	c := on.c
	ctx, cancel := context.WithTimeout(context.Background(), askWithin)
	defer cancel()
	if _, err := s.place(ctx, c, path, s.g.d.Breakpoints.Of(s.state.ProjectID)[path]); err != nil {
		s.g.d.Log.Printf("debug: putting back the breakpoints of %s: %v", path, err)
	}
}

// threads is the program's threads: in Go, its goroutines, and under
// js-debug, those of each of its processes.
func (s *session) threads(ctx context.Context) (proto.DebugThreads, error) {
	procs, err := s.programs()
	if err != nil {
		return proto.DebugThreads{}, err
	}
	out := proto.DebugThreads{Threads: []proto.DebugThread{}}
	var failed error
	for _, p := range procs {
		var b struct {
			Threads []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"threads"`
		}
		if err := s.ask(ctx, p, "threads", map[string]any{}, &b); err != nil {
			failed = err
			continue
		}
		for _, t := range b.Threads[:min(len(b.Threads), proto.MaxDebugThreads-len(out.Threads))] {
			out.Threads = append(out.Threads, proto.DebugThread{ID: p.id(t.ID), Name: cut(t.Name, maxName)})
		}
	}
	if len(out.Threads) == 0 && failed != nil {
		return proto.DebugThreads{}, failed
	}
	return out, nil
}

// pause stops the running program, by the thread named or else its first.
// Delve stops every goroutine either way.
func (s *session) pause(ctx context.Context, thread int) error {
	if thread == 0 {
		t, err := s.threads(ctx)
		if err != nil {
			return err
		}
		if len(t.Threads) > 0 {
			thread = t.Threads[0].ID
		} else if p, err := s.stoppedIn(); err == nil {
			thread = p.id(1)
		}
	}
	p, id, err := s.of(thread)
	if err != nil {
		return err
	}
	return s.ask(ctx, p, "pause", map[string]any{"threadId": id}, nil)
}

// printLog shows what a logpoint wrote in the session's terminal. Only text
// and line breaks are shown, so a value cannot drive the terminal.
func (s *session) printLog(text string) {
	text = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, cut(text, maxValue))
	if text == "" {
		return
	}
	text = strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\r\n") + "\r\n"
	s.g.d.Terminals.Print(s.state.ProjectID, s.terminal, text)
}

// evaluate reads a watch expression in a frame, or with no frame where the
// program last stopped. It is asked in the adapter's watch context, never the
// repl, where Delve also takes its own commands, and an expression that would
// call a function or name a Delve command is refused.
func (s *session) evaluate(ctx context.Context, p proto.DebugEvaluateParams) (proto.DebugVariable, error) {
	expr := strings.TrimSpace(p.Expression)
	if err := watchable(expr); err != nil {
		return proto.DebugVariable{}, err
	}
	var b struct {
		Result  string `json:"result"`
		Type    string `json:"type"`
		Ref     int    `json:"variablesReference"`
		Indexed int    `json:"indexedVariables"`
	}
	in, frame, err := s.of(p.Frame)
	if p.Frame == 0 {
		in, err = s.stoppedIn()
	}
	if err != nil {
		return proto.DebugVariable{}, err
	}
	args := map[string]any{"expression": expr, "context": s.adapter.WatchContext()}
	if p.Frame != 0 {
		args["frameId"] = frame
	}
	if err := s.ask(ctx, in, "evaluate", args, &b); err != nil {
		return proto.DebugVariable{}, err
	}
	return proto.DebugVariable{Name: cut(expr, maxName), Value: cut(b.Result, maxValue), Type: cut(b.Type, maxName), Ref: in.ref(b.Ref), Indexed: b.Indexed}, nil
}

// setVariable sets a child of a scope or variable to a value, which is held
// to the rule for watches: a value, never a call or a Delve command.
func (s *session) setVariable(ctx context.Context, p proto.DebugSetVariableParams) (proto.DebugVariable, error) {
	value := strings.TrimSpace(p.Value)
	if err := watchable(value); err != nil {
		return proto.DebugVariable{}, err
	}
	if p.Name == "" || len(p.Name) > proto.MaxDebugExpression {
		return proto.DebugVariable{}, api.Errorf(proto.CodeInvalid, "name the variable to set")
	}
	var b struct {
		Value   string `json:"value"`
		Type    string `json:"type"`
		Ref     int    `json:"variablesReference"`
		Indexed int    `json:"indexedVariables"`
	}
	in, ref, err := s.of(p.Ref)
	if err != nil {
		return proto.DebugVariable{}, err
	}
	if err := s.ask(ctx, in, "setVariable", map[string]any{"variablesReference": ref, "name": p.Name, "value": value}, &b); err != nil {
		return proto.DebugVariable{}, err
	}
	return proto.DebugVariable{Name: cut(p.Name, maxName), Value: cut(b.Value, maxValue), Type: cut(b.Type, maxName), Ref: in.ref(b.Ref), Indexed: b.Indexed}, nil
}
