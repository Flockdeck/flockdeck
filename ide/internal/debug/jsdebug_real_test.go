package debug

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/cmdline"
	"github.com/jmwri/flockdeck/ide/proto"
)

// jsDebugEnv names js-debug's dapDebugServer.js for TestWithJSDebug. CI sets
// it to a pinned release (.github/scripts/jsdebug-smoke.sh); unset, the test
// is skipped.
const jsDebugEnv = "FLOCKDECK_JSDEBUG"

// processTerminals starts the typed command as a process of its own, in
// place of a shell, and ends it as the terminal's Ctrl+C would.
type processTerminals struct {
	procs   []*exec.Cmd
	mu      sync.Mutex
	printed strings.Builder // what the session printed: the program's output
}

func (p *processTerminals) Launch(_, dir, title, command string, _ []string, _, _ int) (proto.Terminal, int, error) {
	words, err := cmdline.Words(command)
	if err != nil {
		return proto.Terminal{}, 0, err
	}
	cmd := exec.Command(words[0], words[1:]...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		return proto.Terminal{}, 0, err
	}
	p.procs = append(p.procs, cmd)
	return proto.Terminal{ID: "t" + strconv.Itoa(len(p.procs)), Title: title}, cmd.Process.Pid, nil
}

func (p *processTerminals) EndCommand(string, string) {
	for _, c := range p.procs {
		_ = c.Process.Signal(os.Interrupt)
	}
}

func (p *processTerminals) Close(string, string) {}
func (p *processTerminals) Print(_, _, text string) {
	os.Stderr.WriteString(text)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.printed.WriteString(text)
}

func (p *processTerminals) output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.printed.String()
}

func (p *processTerminals) kill() {
	for _, c := range p.procs {
		_ = c.Process.Kill()
		_ = c.Wait()
	}
}

// The program and its files. calc.ts compiles to out/calc.js line for line,
// as its source map says, so a breakpoint in calc.ts is placed only through
// the map. The folder's name has a space and parentheses, as a copy of a
// folder does ("app (2)"), which a glob made from it must still match.
var jsProgram = map[string]string{
	"main.js": `const fs = require("node:fs");
const { total } = require("./out/calc.js");
fs.writeFileSync("pid.txt", String(process.pid));
let n = 3;
const result = total(n);
console.log("total", result);
setInterval(() => {}, 1000);
`,
	"src/calc.ts": `export function total(x: number): number {
  const doubled: number = x * 2;
  return doubled;
}
`,
	"out/calc.js": `"use strict"; Object.defineProperty(exports, "__esModule", { value: true }); exports.total = total; function total(x) {
  const doubled = x * 2;
  return doubled;
}
//# sourceMappingURL=calc.js.map
`,
	"out/calc.js.map": `{"version":3,"file":"calc.js","sources":["../src/calc.ts"],"names":[],"mappings":"AAAA;AACA;AACA;AACA"}
`,
	"calc.test.js": `const test = require("node:test");
const assert = require("node:assert");
const { total } = require("./out/calc.js");
test("doubles", () => {
  const got = total(2);
  assert.strictEqual(got, 4);
});
test("is not run", () => {
  throw new Error("only the named test runs");
});
`,
}

// The whole path against the real js-debug: a breakpoint in JavaScript and
// one in TypeScript through its source map, a variable read and set, Stop
// ending the program, and one node:test test debugged on its own.
func TestWithJSDebug(t *testing.T) {
	server := os.Getenv(jsDebugEnv)
	if server == "" {
		t.Skip(jsDebugEnv + " is not set")
	}
	if runtime.GOOS == "windows" {
		t.Skip("the process check is for Unix")
	}
	dir := filepath.Join(t.TempDir(), "app (2)")
	for name, text := range jsProgram {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bps, err := OpenBreakpoints(BreakpointFile(filepath.Join(t.TempDir(), "breakpoints.json")))
	if err != nil {
		t.Fatal(err)
	}
	states := make(chan proto.DebugState, 64)
	terms := &processTerminals{}
	var g *Debugger
	g = New(Deps{
		Runs: fakeRuns{
			"main": {ID: "main", Name: "main", Command: "node main.js"},
			"unit": {ID: "unit", Name: "unit", Command: "node --test"},
		},
		Breakpoints: bps,
		Resolve:     func(proto.CheckoutParams) (string, error) { return dir, nil },
		Folder:      func(dir, p string) (string, error) { return filepath.Join(dir, p), nil },
		Terminals:   terms,
		Record:      func(context.Context, string, string) {},
		JSDebug:     func() ([]string, error) { return FindJSDebug(server, exec.LookPath) },
		Broadcast: func(_ string, data any) {
			if e, ok := data.(proto.DebugState); ok {
				states <- g.Status(e.ProjectID)
			}
		},
		Log: log.New(io.Discard, "", 0),
	})
	t.Cleanup(func() {
		g.Close()
		terms.kill()
	})
	until := func(state string) proto.DebugState {
		t.Helper()
		for {
			select {
			case s := <-states:
				if s.State == state {
					return s
				}
				if s.State == proto.DebugEnded {
					t.Fatalf("ended waiting for %s: %+v", state, s)
				}
			case <-time.After(30 * time.Second):
				t.Fatalf("no %s", state)
			}
		}
	}
	ctx := context.Background()
	set := func(path string, lines ...int) {
		t.Helper()
		if _, err := g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: path, Breakpoints: at(lines...)}); err != nil {
			t.Fatal(err)
		}
	}
	set("main.js", 5)
	set("src/calc.ts", 3)

	started, err := g.Start(ctx, proto.DebugStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "main", Command: "node main.js", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	stop := until(proto.DebugStopped)
	if stop.Path != "main.js" || stop.Line != 5 {
		t.Fatalf("stopped at %+v", stop)
	}
	s, err := g.session(started.Session)
	if err != nil {
		t.Fatal(err)
	}
	v, frame, scope := variable(t, s, stop.Thread, "n")
	if v.Value != "3" {
		t.Fatalf("n is %+v", v)
	}
	if v, err := s.setVariable(ctx, proto.DebugSetVariableParams{Ref: scope, Name: "n", Value: "7"}); err != nil || v.Value != "7" {
		t.Fatalf("set n: %+v, %v", v, err)
	}
	if v, err := s.evaluate(ctx, proto.DebugEvaluateParams{Frame: frame, Expression: "n"}); err != nil || v.Value != "7" {
		t.Fatalf("n after setting it: %+v, %v", v, err)
	}

	if err := s.step(ctx, "continue", stop.Thread); err != nil {
		t.Fatal(err)
	}
	inTS := until(proto.DebugStopped)
	if inTS.Path != "src/calc.ts" || inTS.Line != 3 {
		t.Fatalf("the TypeScript breakpoint stopped at %+v; its folder is %q", inTS, dir)
	}
	if v, _, _ := variable(t, s, inTS.Thread, "doubled"); v.Value != "14" {
		t.Fatalf("doubled is %+v, after n was set to 7", v)
	}
	if err := s.step(ctx, "continue", inTS.Thread); err != nil {
		t.Fatal(err)
	}
	until(proto.DebugRunning)

	pidText, err := os.ReadFile(filepath.Join(dir, "pid.txt"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidText)))
	if err != nil {
		t.Fatal(err)
	}
	s.stop()
	until(proto.DebugEnded)
	for deadline := time.Now().Add(10 * time.Second); alive(pid); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the program, process %d, still runs after Stop", pid)
		}
	}

	// The breakpoints above stay set for the project; calc.ts's would stop
	// the test first.
	set("main.js")
	set("src/calc.ts")
	set("calc.test.js", 6)
	if _, err := g.StartTest(ctx, proto.DebugStartTestParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "unit", File: "calc.test.js", Name: []string{"doubles"}, Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	inTest := until(proto.DebugStopped)
	if inTest.Path != "calc.test.js" || inTest.Line != 6 {
		t.Fatalf("the test stopped at %+v", inTest)
	}
	ts, err := g.session(inTest.Session)
	if err != nil {
		t.Fatal(err)
	}
	if v, _, _ := variable(t, ts, inTest.Thread, "got"); v.Value != "4" {
		t.Fatalf("got is %+v", v)
	}
	if err := ts.step(ctx, "continue", inTest.Thread); err != nil {
		t.Fatal(err)
	}
	// js-debug says no exit code; node:test's own summary says what ran, in
	// its spec or its TAP reporter's words.
	end := until(proto.DebugEnded)
	out := terms.output()
	ran := regexp.MustCompile(`(?m)^(#|ℹ) pass 1\r?$`).MatchString(out) && regexp.MustCompile(`(?m)^(#|ℹ) fail 0\r?$`).MatchString(out)
	if end.Error != "" || end.ExitCode != nil && *end.ExitCode != 0 || !ran {
		t.Fatalf("the test run ended %+v, printing:\n%s\nonly the named test runs, and it passes", end, out)
	}
}

// variable is the variable called name in a scope of the top frame of
// thread, with the frame and the scope it is in.
func variable(t *testing.T, s *session, thread int, name string) (v proto.DebugVariable, frame, scope int) {
	t.Helper()
	ctx := context.Background()
	stack, err := s.stack(ctx, thread)
	if err != nil || len(stack.Frames) == 0 {
		t.Fatalf("stack %+v, %v", stack, err)
	}
	frame = stack.Frames[0].ID
	scopes, err := s.scopes(ctx, frame)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, sc := range scopes.Scopes {
		vars, err := s.variables(ctx, proto.DebugVariablesParams{Ref: sc.Ref})
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range vars.Variables {
			if v.Name == name {
				return v, frame, sc.Ref
			}
			seen = append(seen, v.Name)
		}
	}
	t.Fatalf("no %s in the top frame, which has %v", name, seen)
	return proto.DebugVariable{}, 0, 0
}

// alive reports whether the process pid still runs.
func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}
