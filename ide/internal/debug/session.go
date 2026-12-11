package debug

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

const (
	// launchWithin is how long a build and launch may take.
	launchWithin = 10 * time.Minute
	// askWithin is how long any other request may take.
	askWithin = 30 * time.Second
)

// session is one run of a program under an adapter.
type session struct {
	g        *Debugger
	endpoint *endpoint
	dir, at  string // the checkout, and the folder the program runs in

	initialized chan struct{}
	initOnce    sync.Once

	mu    sync.Mutex
	c     *client
	state proto.DebugState
	stops int // counts stops and resumes, so a late stop does not win
	ended bool
	exit  *int
	// unplaced is, by path, the breakpoint lines the adapter could not place.
	unplaced map[string][]int
}

// run connects to the adapter, launches the program with the project's
// breakpoints, and follows its events until it ends.
func (s *session) run(shell int, l GoLaunch) {
	conn, err := s.endpoint.acceptOne()
	if err != nil {
		s.end(err)
		return
	}
	if err := s.g.checkPeer(conn, shell); err != nil {
		conn.Close()
		s.end(err)
		return
	}
	c := newClient(conn)
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		c.close(nil)
		return
	}
	s.c = c
	s.mu.Unlock()
	go s.follow(c)
	if err := s.launch(c, l); err != nil {
		s.end(err)
	}
}

func (s *session) launch(c *client, l GoLaunch) error {
	ctx, cancel := context.WithTimeout(context.Background(), askWithin)
	defer cancel()
	init := map[string]any{"clientID": "flockdeck", "clientName": "Flockdeck", "adapterID": "go", "linesStartAt1": true, "columnsStartAt1": true, "pathFormat": "path"}
	if err := c.call(ctx, "initialize", init, nil); err != nil {
		return err
	}
	args := map[string]any{
		"request": "launch", "mode": l.Mode, "program": l.Program, "args": append([]string{}, l.Args...), "cwd": s.at,
		"maxStringLen": 1000, "maxArrayValues": proto.MaxDebugVariables,
	}
	if len(l.BuildFlags) > 0 {
		args["buildFlags"] = quoteFlags(l.BuildFlags)
	}
	launched := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), launchWithin)
		defer cancel()
		launched <- c.call(ctx, "launch", args, nil)
	}()
	// Delve says initialized once the program is built; others before the
	// launch is answered. Breakpoints go in between.
	select {
	case <-s.initialized:
	case err := <-launched:
		if err != nil {
			return err
		}
		launched <- nil
		select {
		case <-s.initialized:
		case <-c.done:
			return c.failure()
		}
	case <-c.done:
		return c.failure()
	}
	told := false
	for path, lines := range s.g.d.Breakpoints.Of(s.state.ProjectID) {
		changed, err := s.sendBreakpoints(ctx, c, path, lines)
		if err != nil {
			s.g.d.Log.Printf("debug: breakpoints of %s: %v", path, err)
		}
		told = told || changed
	}
	if told {
		s.g.d.Broadcast("debug.breakpointsChanged", proto.ProjectParams{ProjectID: s.state.ProjectID})
	}
	if err := c.call(ctx, "configurationDone", map[string]any{}, nil); err != nil {
		return err
	}
	if err := <-launched; err != nil {
		return err
	}
	s.mu.Lock()
	if s.state.State == proto.DebugStarting {
		s.state.State = proto.DebugRunning
		s.mu.Unlock()
		s.g.publish(s.current())
		return nil
	}
	s.mu.Unlock()
	return nil
}

// follow handles the adapter's events until the connection ends.
func (s *session) follow(c *client) {
	for m := range c.events {
		switch m.Event {
		case "initialized":
			s.initOnce.Do(func() { close(s.initialized) })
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
			go s.stopped(c, n, b.Reason, b.ThreadID)
		case "continued":
			s.resumed()
		case "exited":
			var b struct {
				ExitCode int `json:"exitCode"`
			}
			_ = json.Unmarshal(m.Body, &b)
			s.mu.Lock()
			s.exit = &b.ExitCode
			s.mu.Unlock()
		case "terminated":
			go s.stop()
		}
	}
	err := c.failure()
	s.mu.Lock()
	stopping := s.ended
	s.mu.Unlock()
	if !stopping && errors.Is(err, errTooLarge) {
		s.end(err)
		return
	}
	s.end(nil)
}

// stopped finds where the thread stopped and says so, unless the program has
// moved on since.
func (s *session) stopped(c *client, n int, reason string, thread int) {
	ctx, cancel := context.WithTimeout(context.Background(), askWithin)
	defer cancel()
	var top struct {
		StackFrames []stackFrame `json:"stackFrames"`
	}
	_ = c.call(ctx, "stackTrace", map[string]any{"threadId": thread, "startFrame": 0, "levels": 1}, &top)
	s.mu.Lock()
	if s.stops != n || s.ended {
		s.mu.Unlock()
		return
	}
	s.state.State, s.state.Reason, s.state.Thread = proto.DebugStopped, reason, thread
	s.state.Path, s.state.Line = "", 0
	if len(top.StackFrames) > 0 {
		f := top.StackFrames[0]
		s.state.Path, s.state.Line = relative(s.dir, f.Source.Path), f.Line
	}
	state := s.state
	s.mu.Unlock()
	s.g.publish(state)
}

// resumed marks the program running again.
func (s *session) resumed() {
	s.mu.Lock()
	if s.ended || s.state.State == proto.DebugRunning {
		s.mu.Unlock()
		return
	}
	s.stops++
	s.state.State, s.state.Reason, s.state.Thread, s.state.Path, s.state.Line = proto.DebugRunning, "", 0, "", 0
	state := s.state
	s.mu.Unlock()
	s.g.publish(state)
}

func (s *session) current() proto.DebugState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// end finishes the session once, with why if it failed.
func (s *session) end(err error) {
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	s.ended = true
	c := s.c
	s.state.State, s.state.Reason, s.state.Thread, s.state.Path, s.state.Line = proto.DebugEnded, "", 0, "", 0
	if err != nil {
		s.state.Error = err.Error()
	}
	s.state.ExitCode = s.exit
	state := s.state
	hadUnplaced := len(s.unplaced) > 0
	s.unplaced = nil
	s.mu.Unlock()
	s.initOnce.Do(func() { close(s.initialized) })
	s.endpoint.close()
	if c != nil {
		c.close(nil)
	}
	s.g.forget(s)
	s.g.publish(state)
	if hadUnplaced {
		s.g.d.Broadcast("debug.breakpointsChanged", proto.ProjectParams{ProjectID: state.ProjectID})
	}
}

// stop ends the program and the session.
func (s *session) stop() {
	s.mu.Lock()
	c, ended := s.c, s.ended
	s.mu.Unlock()
	if ended {
		return
	}
	if c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = c.call(ctx, "disconnect", map[string]any{"terminateDebuggee": true}, nil)
		cancel()
	}
	s.end(nil)
}

// connected is the adapter's client, once the session has one.
func (s *session) connected() (*client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return nil, api.Errorf(proto.CodeNotFound, "that debug session has ended")
	}
	if s.c == nil {
		return nil, api.Errorf(proto.CodeUnavailable, "the debugger is still starting")
	}
	return s.c, nil
}

func (s *session) ask(ctx context.Context, command string, args, body any) error {
	c, err := s.connected()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, askWithin)
	defer cancel()
	if err := c.call(ctx, command, args, body); err != nil {
		return api.Errorf(proto.CodeUnavailable, "the debugger: %s", err.Error())
	}
	return nil
}

// step continues or steps a thread; the program is running until it stops
// again. It is marked running first: the adapter can say it stopped again
// before it answers the step.
func (s *session) step(ctx context.Context, command string, thread int) error {
	was := s.current()
	s.resumed()
	if err := s.ask(ctx, command, map[string]any{"threadId": thread}, nil); err != nil {
		s.restore(was)
		return err
	}
	return nil
}

// restore puts back the state before a step the adapter refused, unless
// something has happened since.
func (s *session) restore(was proto.DebugState) {
	s.mu.Lock()
	if s.ended || s.state.State != proto.DebugRunning || was.State != proto.DebugStopped {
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
	if err := s.ask(ctx, "stackTrace", map[string]any{"threadId": thread, "startFrame": 0, "levels": proto.MaxDebugFrames}, &b); err != nil {
		return proto.DebugStack{}, err
	}
	out := proto.DebugStack{Frames: []proto.DebugFrame{}}
	for _, f := range b.StackFrames[:min(len(b.StackFrames), proto.MaxDebugFrames)] {
		frame := proto.DebugFrame{ID: f.ID, Name: cut(f.Name, maxName), Path: relative(s.dir, f.Source.Path), Line: f.Line, Col: f.Column}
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
	if err := s.ask(ctx, "scopes", map[string]any{"frameId": frame}, &b); err != nil {
		return proto.DebugScopes{}, err
	}
	out := proto.DebugScopes{Scopes: []proto.DebugScope{}}
	for _, sc := range b.Scopes[:min(len(b.Scopes), maxScopes)] {
		out.Scopes = append(out.Scopes, proto.DebugScope{Name: cut(sc.Name, maxName), Ref: sc.Ref})
	}
	return out, nil
}

// variables is one page of a scope's or variable's children. Only an array or
// slice is paged; asked with a count, its elements come from start.
func (s *session) variables(ctx context.Context, p proto.DebugVariablesParams) (proto.DebugVariables, error) {
	args := map[string]any{"variablesReference": p.Ref}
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
	if err := s.ask(ctx, "variables", args, &b); err != nil {
		return proto.DebugVariables{}, err
	}
	out := proto.DebugVariables{Variables: []proto.DebugVariable{}}
	for _, v := range b.Variables[:min(len(b.Variables), proto.MaxDebugVariables)] {
		out.Variables = append(out.Variables, proto.DebugVariable{Name: cut(v.Name, maxName), Value: cut(v.Value, maxValue), Type: cut(v.Type, maxName), Ref: v.Ref, Indexed: v.Indexed})
	}
	return out, nil
}

// setBreakpoints hands a file's breakpoints to the adapter, once it is
// connected, and says whether what the window shows changed.
func (s *session) setBreakpoints(ctx context.Context, path string, lines []int) (bool, error) {
	c, err := s.connected()
	if err != nil {
		return false, nil // they go with the launch
	}
	return s.sendBreakpoints(ctx, c, path, lines)
}

// sendBreakpoints sets one file's breakpoints in the adapter. A line it
// moved, say to the next statement, is moved in the store, and one it could
// not place is noted. It says whether either changed what the window shows.
func (s *session) sendBreakpoints(ctx context.Context, c *client, path string, lines []int) (bool, error) {
	bps := make([]map[string]int, len(lines))
	for i, l := range lines {
		bps[i] = map[string]int{"line": l}
	}
	source := map[string]string{"path": filepath.Join(s.dir, filepath.FromSlash(path))}
	var b struct {
		Breakpoints []struct {
			Verified bool `json:"verified"`
			Line     int  `json:"line"`
		} `json:"breakpoints"`
	}
	if err := c.call(ctx, "setBreakpoints", map[string]any{"source": source, "breakpoints": bps}, &b); err != nil {
		return false, err
	}
	var unplaced []int
	placed := slices.Clone(lines)
	moved := false
	// The answer lists the breakpoints in the order they were sent.
	for i, bp := range b.Breakpoints[:min(len(b.Breakpoints), len(lines))] {
		switch {
		case !bp.Verified:
			unplaced = append(unplaced, lines[i])
		case bp.Line > 0 && bp.Line != lines[i]:
			placed[i], moved = bp.Line, true
		}
	}
	if moved {
		if _, err := s.g.d.Breakpoints.Set(s.state.ProjectID, path, placed); err != nil {
			s.g.d.Log.Printf("debug: moving breakpoints of %s: %v", path, err)
		}
	}
	s.mu.Lock()
	was := s.unplaced[path]
	if s.unplaced == nil {
		s.unplaced = map[string][]int{}
	}
	if len(unplaced) == 0 {
		delete(s.unplaced, path)
	} else {
		s.unplaced[path] = unplaced
	}
	s.mu.Unlock()
	return moved || !slices.Equal(was, unplaced), nil
}

// unplacedLines is, by path, the breakpoints the adapter could not place.
func (s *session) unplacedLines() map[string][]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]int{}
	for p, l := range s.unplaced {
		out[p] = slices.Clone(l)
	}
	return out
}

// pause stops the running program, by its first thread.
func (s *session) pause(ctx context.Context) error {
	var b struct {
		Threads []struct {
			ID int `json:"id"`
		} `json:"threads"`
	}
	if err := s.ask(ctx, "threads", map[string]any{}, &b); err != nil {
		return err
	}
	thread := 1
	if len(b.Threads) > 0 {
		thread = b.Threads[0].ID
	}
	return s.ask(ctx, "pause", map[string]any{"threadId": thread}, nil)
}

// evaluate reads a watch expression in a frame. It is asked in the watch
// context, never the repl, where Delve also takes its own commands, and an
// expression that would call a function or name a Delve command is refused.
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
	if err := s.ask(ctx, "evaluate", map[string]any{"expression": expr, "frameId": p.Frame, "context": "watch"}, &b); err != nil {
		return proto.DebugVariable{}, err
	}
	return proto.DebugVariable{Name: cut(expr, maxName), Value: cut(b.Result, maxValue), Type: cut(b.Type, maxName), Ref: b.Ref, Indexed: b.Indexed}, nil
}

// watchable refuses an expression that is empty, too long, or starts with the
// word call or dlv, in any case.
func watchable(expr string) error {
	switch {
	case expr == "":
		return api.Errorf(proto.CodeInvalid, "type an expression to watch")
	case len(expr) > proto.MaxDebugExpression:
		return api.Errorf(proto.CodeTooLarge, "an expression is at most %d bytes", proto.MaxDebugExpression)
	}
	lower := strings.ToLower(expr)
	for _, word := range []string{"call", "dlv"} {
		rest, ok := strings.CutPrefix(lower, word)
		if ok && (rest == "" || !identifier(rune(rest[0]))) {
			return api.Errorf(proto.CodeInvalid, "a watch reads values; it cannot call a function or run a debugger command")
		}
	}
	return nil
}

func identifier(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
