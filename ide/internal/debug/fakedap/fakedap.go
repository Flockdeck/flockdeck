// Package fakedap is a debug adapter for the tests. It runs no program: it
// walks the lines of one file, stopping at breakpoints, as a program running
// top to bottom would. Step into enters a function "inner" at line 1 of the
// same file, and step out returns to the line after the call. Its variables
// are fixed: n, a slice items of 250 ints, and a struct opts with a Port. A
// breakpoint past the last line cannot be placed, and Moves moves a line, as
// an adapter moves one to the next statement. Watches know n and items.
package fakedap

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sync"
)

// Adapter is one fake session. Path is the file it runs, Lines its length.
type Adapter struct {
	Path  string
	Lines int
	Moves map[int]int

	mu       sync.Mutex
	requests []Request
	w        io.Writer
	wmu      sync.Mutex
	seq      int
	breaks   []int
	frames   []frame // innermost last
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
		a.mu.Lock()
		a.requests = append(a.requests, Request{m.Command, args})
		a.mu.Unlock()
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
		a.frames = []frame{{"main.main", 1}}
		a.reply(m, nil)
		a.event("initialized", nil)
	case "setBreakpoints":
		a.breaks = nil
		var verified []map[string]any
		bps, _ := args["breakpoints"].([]any)
		for _, b := range bps {
			line := num(b.(map[string]any)["line"])
			if to, ok := a.Moves[line]; ok {
				line = to
			}
			if line > a.Lines {
				verified = append(verified, map[string]any{"verified": false, "line": line, "message": "no code at this line"})
				continue
			}
			a.breaks = append(a.breaks, line)
			verified = append(verified, map[string]any{"verified": true, "line": line})
		}
		slices.Sort(a.breaks)
		a.reply(m, map[string]any{"breakpoints": verified})
	case "configurationDone":
		a.reply(m, nil)
		a.runFrom(1)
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
		a.event("stopped", map[string]any{"reason": "pause", "threadId": 1})
	case "evaluate":
		switch args["expression"] {
		case "n":
			a.reply(m, map[string]any{"result": "3", "type": "int"})
		case "items":
			a.reply(m, map[string]any{"result": "[]int len: 250", "type": "[]int", "variablesReference": 2000, "indexedVariables": 250})
		default:
			a.send(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Message: "could not find symbol value for " + fmt.Sprint(args["expression"])})
		}
	case "threads":
		a.reply(m, map[string]any{"threads": []any{map[string]any{"id": 1, "name": "main"}}})
	case "stackTrace":
		var frames []any
		for i := len(a.frames) - 1; i >= 0; i-- {
			f := a.frames[i]
			frames = append(frames, map[string]any{"id": len(a.frames) - i, "name": f.name, "line": f.line, "column": 1, "source": map[string]any{"name": "main.go", "path": a.Path}})
		}
		frames = append(frames, map[string]any{"id": 99, "name": "runtime.main", "line": 250, "column": 1, "source": map[string]any{"name": "proc.go", "path": "/usr/local/go/src/runtime/proc.go"}})
		if levels := num(args["levels"]); levels > 0 && levels < len(frames) {
			frames = frames[:levels]
		}
		a.reply(m, map[string]any{"stackFrames": frames, "totalFrames": len(frames)})
	case "scopes":
		a.reply(m, map[string]any{"scopes": []any{map[string]any{"name": "Locals", "variablesReference": 1000 + num(args["frameId"])}}})
	case "variables":
		a.reply(m, map[string]any{"variables": variables(num(args["variablesReference"]), num(args["start"]), num(args["count"]))})
	case "disconnect":
		a.reply(m, nil)
		return false
	default:
		a.send(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Message: "the fake does not know " + m.Command})
	}
	return true
}

func variables(ref, start, count int) []any {
	switch {
	case ref == 2000:
		var out []any
		for i := start; i < start+count && i < 250; i++ {
			out = append(out, map[string]any{"name": fmt.Sprintf("[%d]", i), "value": fmt.Sprint(i * 2), "type": "int"})
		}
		return out
	case ref == 3000:
		return []any{map[string]any{"name": "Port", "value": "8080", "type": "int"}}
	case ref > 1000 && ref < 2000:
		return []any{
			map[string]any{"name": "n", "value": "3", "type": "int"},
			map[string]any{"name": "items", "value": "[]int len: 250, cap: 250, [...]", "type": "[]int", "variablesReference": 2000, "indexedVariables": 250},
			map[string]any{"name": "opts", "value": "main.Options {Port: 8080}", "type": "main.Options", "variablesReference": 3000},
		}
	}
	return []any{}
}

func (a *Adapter) top() *frame { return &a.frames[len(a.frames)-1] }

// runFrom runs to the first breakpoint at or after line in the outer frame,
// or to the end.
func (a *Adapter) runFrom(line int) {
	a.frames = a.frames[:1]
	for _, b := range a.breaks {
		if b >= line {
			a.top().line = b
			a.event("stopped", map[string]any{"reason": "breakpoint", "threadId": 1})
			return
		}
	}
	a.exit()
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
}
