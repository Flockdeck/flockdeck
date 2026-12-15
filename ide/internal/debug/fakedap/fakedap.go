// Package fakedap is a debug adapter for the tests. It runs no program: it
// walks the lines of one file, stopping at breakpoints, as a program running
// top to bottom would. Step into enters a function "inner" at line 1 of the
// same file, and step out returns to the line after the call. Its variables
// are n, a slice items of 250 ints, and a struct opts with a Port; n can be
// set to a number, and nothing else can. A
// breakpoint past the last line cannot be placed, and Moves moves a line, as
// an adapter moves one to the next statement. Watches know n and items.
//
// The walk goes through the file Repeat times, as a loop would. A condition
// is "true" or "false"; any other does not parse, and its breakpoint is not
// taken. A hit count is "N" or "== N", ">= N" or "% N". A logpoint writes its
// message as output, with {n} replaced by n. There are two threads, main and
// worker; a pause stops the one named.
//
// With Parent set, it is instead the launch's own session of an adapter that
// debugs in child sessions, as js-debug does: its launch asks the client for
// one child session, and it runs nothing itself. Its client then connects
// again, to another fake, whose Exited ends the parent.
package fakedap

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Adapter is one fake session. Path is the file it runs, Lines its length.
type Adapter struct {
	Path   string
	Lines  int
	Moves  map[int]int
	Repeat int
	// Parent makes the fake a launch's own session; see the package.
	Parent bool
	// Exited is called once the program has ended.
	Exited func()
	// BindLate answers each breakpoint it takes as not yet verified, and
	// says it is in a breakpoint event at configurationDone, as js-debug
	// does for a script that has not loaded yet.
	BindLate bool
	// ZeroFrames numbers the frames of a stack from 0, as js-debug does;
	// otherwise they start at 1.
	ZeroFrames bool
	// NoLaunch answers initialize and never the launch, as an adapter
	// that hangs at its start does.
	NoLaunch bool
	// NoConfigurationDone never answers configurationDone, as a busy
	// adapter that has not yet when the program ends.
	NoConfigurationDone bool
	// CrashOn is a command on which the fake drops the connection without an
	// answer or a terminated event, as an adapter that crashes does.
	CrashOn string

	mu       sync.Mutex
	requests []Request
	answers  []Request
	w        io.Writer
	wmu      sync.Mutex
	seq      int
	breaks   []breakpoint
	frames   []frame // innermost last
	pass     int
	n        string // the value of n, once set
	ids      int    // the last breakpoint id given
	late     []map[string]any
}

type breakpoint struct {
	line            int
	condition, hits string
	log             string
	count           int
}

// stops counts a hit and says whether it stops the program.
func (b *breakpoint) stops() bool {
	if b.condition == "false" {
		return false
	}
	b.count++
	op, n := "==", b.hits
	for _, o := range []string{">=", "==", "%"} {
		if rest, ok := strings.CutPrefix(b.hits, o); ok {
			op, n = o, rest
			break
		}
	}
	want, err := strconv.Atoi(strings.TrimSpace(n))
	switch {
	case b.hits == "" || err != nil:
		return true
	case op == ">=":
		return b.count >= want
	case op == "%":
		return want > 0 && b.count%want == 0
	}
	return b.count == want
}

type frame struct {
	name string
	line int
}

// Request is a request the fake was sent.
type Request struct {
	Command   string
	Arguments map[string]any
}

type message struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	Command    string          `json:"command,omitempty"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	RequestSeq int             `json:"request_seq,omitempty"`
	Success    bool            `json:"success"`
	Message    string          `json:"message,omitempty"`
	Body       any             `json:"body,omitempty"`
	Event      string          `json:"event,omitempty"`
}

// Answers is the client's responses to the fake's own requests, by command,
// with success as the argument "success".
func (a *Adapter) Answers() []Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.answers)
}

// Requests is what the fake was sent so far.
func (a *Adapter) Requests() []Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.requests)
}

// Serve answers on conn until it closes or the client disconnects.
func (a *Adapter) Serve(conn io.ReadWriteCloser) {
	defer conn.Close()
	a.w = conn
	r := bufio.NewReader(conn)
	for {
		var length int
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if line == "\r\n" {
				break
			}
			fmt.Sscanf(line, "Content-Length: %d", &length)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var m message
		if json.Unmarshal(body, &m) != nil {
			return
		}
		var args map[string]any
		_ = json.Unmarshal(m.Arguments, &args)
		if m.Type == "response" {
			a.mu.Lock()
			a.answers = append(a.answers, Request{m.Command, map[string]any{"success": m.Success}})
			a.mu.Unlock()
			continue
		}
		a.mu.Lock()
		a.requests = append(a.requests, Request{m.Command, args})
		a.mu.Unlock()
		if a.CrashOn != "" && m.Command == a.CrashOn {
			return
		}
		if !a.answer(m, args) {
			return
		}
	}
}

func (a *Adapter) send(m message) {
	a.wmu.Lock()
	defer a.wmu.Unlock()
	a.seq++
	m.Seq = a.seq
	b, _ := json.Marshal(m)
	fmt.Fprintf(a.w, "Content-Length: %d\r\n\r\n%s", len(b), b)
}

func (a *Adapter) reply(m message, body any) {
	a.send(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Success: true, Body: body})
}

func (a *Adapter) event(name string, body any) {
	a.send(message{Type: "event", Event: name, Body: body})
}

func num(v any) int {
	f, _ := v.(float64)
	return int(f)
}

// answer handles one request, and says whether to go on.
func (a *Adapter) answer(m message, args map[string]any) bool {
	switch m.Command {
	case "initialize":
		a.reply(m, map[string]any{"supportsConfigurationDoneRequest": true})
	case "launch":
		if a.NoLaunch {
			return true
		}
		a.frames = []frame{{"main.main", 1}}
		a.reply(m, nil)
		a.event("initialized", nil)
		if a.Parent {
			a.send(message{Type: "request", Command: "startDebugging", Arguments: json.RawMessage(`{"request":"launch","configuration":{"type":"pwa-node","name":"server.js","__pendingTargetId":"t1"}}`)})
		}
	case "setBreakpoints":
		a.breaks = nil
		var verified []map[string]any
		bps, _ := args["breakpoints"].([]any)
		for _, b := range bps {
			sent := b.(map[string]any)
			bp := breakpoint{line: num(sent["line"])}
			bp.condition, _ = sent["condition"].(string)
			bp.hits, _ = sent["hitCondition"].(string)
			bp.log, _ = sent["logMessage"].(string)
			if to, ok := a.Moves[bp.line]; ok {
				bp.line = to
			}
			switch {
			case bp.line > a.Lines:
				verified = append(verified, map[string]any{"verified": false, "line": bp.line, "message": "no code at this line"})
				continue
			case bp.condition != "" && bp.condition != "true" && bp.condition != "false":
				verified = append(verified, map[string]any{"verified": false, "line": bp.line, "message": "could not parse the condition"})
				continue
			}
			a.breaks = append(a.breaks, bp)
			a.ids++
			if a.BindLate {
				verified = append(verified, map[string]any{"id": a.ids, "verified": false, "line": bp.line, "message": "not yet loaded"})
				a.late = append(a.late, map[string]any{"id": a.ids, "verified": true, "line": bp.line})
				continue
			}
			verified = append(verified, map[string]any{"id": a.ids, "verified": true, "line": bp.line})
		}
		slices.SortFunc(a.breaks, func(x, y breakpoint) int { return x.line - y.line })
		a.reply(m, map[string]any{"breakpoints": verified})
	case "configurationDone":
		if a.NoConfigurationDone {
			return true
		}
		a.reply(m, nil)
		for _, bp := range a.late {
			a.event("breakpoint", map[string]any{"reason": "changed", "breakpoint": bp})
		}
		a.late = nil
		if !a.Parent {
			a.runFrom(1)
		}
	case "continue":
		a.reply(m, map[string]any{"allThreadsContinued": true})
		a.runFrom(a.top().line + 1)
	case "next":
		a.reply(m, nil)
		a.stepTo(a.top().line + 1)
	case "stepIn":
		a.reply(m, nil)
		a.frames = append(a.frames, frame{"main.inner", 1})
		a.event("stopped", map[string]any{"reason": "step", "threadId": 1})
	case "stepOut":
		a.reply(m, nil)
		if len(a.frames) > 1 {
			a.frames = a.frames[:len(a.frames)-1]
		}
		a.stepTo(a.top().line + 1)
	case "pause":
		a.reply(m, nil)
		a.event("stopped", map[string]any{"reason": "pause", "threadId": num(args["threadId"])})
	case "evaluate":
		switch args["expression"] {
		case "n":
			a.reply(m, map[string]any{"result": a.valueOfN(), "type": "int"})
		case "items":
			a.reply(m, map[string]any{"result": "[]int len: 250", "type": "[]int", "variablesReference": 2000, "indexedVariables": 250})
		default:
			a.send(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Message: "could not find symbol value for " + fmt.Sprint(args["expression"])})
		}
	case "threads":
		a.reply(m, map[string]any{"threads": []any{map[string]any{"id": 1, "name": "main"}, map[string]any{"id": 2, "name": "worker"}}})
	case "stackTrace":
		var frames []any
		first := 1
		if a.ZeroFrames {
			first = 0
		}
		for i := len(a.frames) - 1; i >= 0; i-- {
			f := a.frames[i]
			frames = append(frames, map[string]any{"id": len(a.frames) - 1 - i + first, "name": f.name, "line": f.line, "column": 1, "source": map[string]any{"name": "main.go", "path": a.Path}})
		}
		frames = append(frames, map[string]any{"id": 99, "name": "runtime.main", "line": 250, "column": 1, "source": map[string]any{"name": "proc.go", "path": "/usr/local/go/src/runtime/proc.go"}})
		if levels := num(args["levels"]); levels > 0 && levels < len(frames) {
			frames = frames[:levels]
		}
		a.reply(m, map[string]any{"stackFrames": frames, "totalFrames": len(frames)})
	case "scopes":
		a.reply(m, map[string]any{"scopes": []any{map[string]any{"name": "Locals", "variablesReference": 1000 + num(args["frameId"])}}})
	case "variables":
		a.reply(m, map[string]any{"variables": variables(num(args["variablesReference"]), num(args["start"]), num(args["count"]), a.valueOfN())})
	case "setVariable":
		ref, name, value := num(args["variablesReference"]), fmt.Sprint(args["name"]), fmt.Sprint(args["value"])
		if _, err := strconv.Atoi(value); err != nil || name != "n" || ref < 1000 || ref >= 2000 {
			a.send(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Message: "cannot set " + name + " to " + value})
			break
		}
		a.n = value
		a.reply(m, map[string]any{"value": value, "type": "int"})
	case "disconnect":
		a.reply(m, nil)
		return false
	default:
		a.send(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Message: "the fake does not know " + m.Command})
	}
	return true
}

// valueOfN is n's value: 3 until it is set.
func (a *Adapter) valueOfN() string {
	if a.n == "" {
		return "3"
	}
	return a.n
}

func variables(ref, start, count int, n string) []any {
	switch {
	case ref == 2000:
		var out []any
		for i := start; i < start+count && i < 250; i++ {
			out = append(out, map[string]any{"name": fmt.Sprintf("[%d]", i), "value": fmt.Sprint(i * 2), "type": "int"})
		}
		return out
	case ref == 3000:
		return []any{map[string]any{"name": "Port", "value": "8080", "type": "int"}}
	case ref >= 1000 && ref < 2000:
		return []any{
			map[string]any{"name": "n", "value": n, "type": "int"},
			map[string]any{"name": "items", "value": "[]int len: 250, cap: 250, [...]", "type": "[]int", "variablesReference": 2000, "indexedVariables": 250},
			map[string]any{"name": "opts", "value": "main.Options {Port: 8080}", "type": "main.Options", "variablesReference": 3000},
		}
	}
	return []any{}
}

func (a *Adapter) top() *frame { return &a.frames[len(a.frames)-1] }

// runFrom runs from line in the outer frame to the next breakpoint that
// stops, writing what logpoints on the way say, or to the end.
func (a *Adapter) runFrom(line int) {
	a.frames = a.frames[:1]
	for {
		for i := range a.breaks {
			b := &a.breaks[i]
			if b.line < line || !b.stops() {
				continue
			}
			if b.log != "" {
				a.event("output", map[string]any{"category": "stdout", "output": strings.ReplaceAll(b.log, "{n}", "3") + "\n"})
				continue
			}
			a.top().line = b.line
			a.event("stopped", map[string]any{"reason": "breakpoint", "threadId": 1})
			return
		}
		a.pass++
		if a.pass >= max(a.Repeat, 1) {
			a.exit()
			return
		}
		line = 1
	}
}

func (a *Adapter) stepTo(line int) {
	if line > a.Lines {
		a.exit()
		return
	}
	a.top().line = line
	a.event("stopped", map[string]any{"reason": "step", "threadId": 1})
}

func (a *Adapter) exit() {
	a.event("exited", map[string]any{"exitCode": 0})
	a.event("terminated", nil)
	if a.Exited != nil {
		a.Exited()
	}
}

// End says the program has ended, as a parent does once its child has.
func (a *Adapter) End() { a.event("terminated", nil) }
