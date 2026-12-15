package debug

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/debug/fakedap"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestNodeCommandsAreReadForJSDebug(t *testing.T) {
	for command, want := range map[string]NodeLaunch{
		"node server.js --port 8080":        {Program: "node", Args: []string{"server.js", "--port", "8080"}},
		"npm run dev":                       {Program: "npm", Args: []string{"run", "dev"}},
		"npx tsx src/main.ts":               {Program: "npx", Args: []string{"tsx", "src/main.ts"}},
		"node --import tsx --test 'a b.ts'": {Program: "node", Args: []string{"--import", "tsx", "--test", "a b.ts"}},
	} {
		if got, err := ParseNode(command); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v, %v", command, got, err)
		}
	}
	for _, command := range []string{"", "deno run main.ts", "node server.js | tee out", "bash -c 'node x'", "node $(which x)"} {
		if got, err := ParseNode(command); err == nil {
			t.Errorf("%q was taken as %+v", command, got)
		}
	}
}

// js-debug is found where it was installed: the path in Settings, run under
// node for its dapDebugServer.js, or else on the PATH. A path that is not
// there, or nothing found, says how to give one.
func TestJSDebugIsFoundWhereItWasInstalled(t *testing.T) {
	dir := t.TempDir()
	server := filepath.Join(dir, "js-debug", "src", "dapDebugServer.js")
	program := filepath.Join(dir, "bin", "js-debug-adapter")
	for _, p := range []string{server, program} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o755)
	}
	found := func(string) (string, error) { return "/usr/local/bin/js-debug-adapter", nil }
	missing := func(string) (string, error) { return "", errors.New("not found") }
	if got, err := FindJSDebug(server, missing); err != nil || !slices.Equal(got, []string{"node", server}) {
		t.Errorf("the server script: %q, %v", got, err)
	}
	if got, err := FindJSDebug(program, missing); err != nil || !slices.Equal(got, []string{program}) {
		t.Errorf("a program: %q, %v", got, err)
	}
	if got, err := FindJSDebug("", found); err != nil || !slices.Equal(got, []string{"js-debug-adapter"}) {
		t.Errorf("on the PATH: %q, %v", got, err)
	}
	for _, set := range []string{filepath.Join(dir, "gone.js"), dir} {
		if _, err := FindJSDebug(set, found); err == nil || !strings.Contains(err.Error(), "Settings") {
			t.Errorf("%s: %v", set, err)
		}
	}
	if _, err := FindJSDebug("", missing); err == nil || !strings.Contains(err.Error(), "dapDebugServer.js") {
		t.Errorf("nothing installed: %v", err)
	}
}

// requestsOf is the arguments of each request of a command a fake was sent.
func requestsOf(a *fakedap.Adapter, command string) []map[string]any {
	var out []map[string]any
	for _, r := range a.Requests() {
		if r.Command == command {
			out = append(out, r.Arguments)
		}
	}
	return out
}

// A Node.js program is launched by js-debug's own session, which asks for a
// child session; the host connects again for it, and the breakpoints,
// stepping, variables and watches go to the child, with ids the window can
// tell apart from another child's.
func TestANodeProgramIsDebuggedInJSDebugsChildSession(t *testing.T) {
	skipPipeRace(t)
	command := "node server.js --port 8080"
	f := newFixture(t, command)
	ctx := context.Background()
	if _, err := f.g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(5)}); err != nil {
		t.Fatal(err)
	}
	started := f.start(t, command)
	stop := f.until(t, proto.DebugStopped)
	if stop.Path != "main.go" || stop.Line != 5 || stop.Thread>>idBits != 1 {
		t.Fatalf("stopped %+v", stop)
	}
	if typed := f.terms.typed[0]; !strings.HasPrefix(typed, "js-debug-adapter ") {
		t.Errorf("typed %q", typed)
	}
	launches := requestsOf(f.terms.parent, "launch")
	if len(launches) != 1 {
		t.Fatalf("the parent was launched %d times", len(launches))
	}
	want := map[string]any{"type": "pwa-node", "runtimeExecutable": "node", "runtimeArgs": []any{"server.js", "--port", "8080"}, "cwd": f.dir, "console": "internalConsole", "autoAttachChildProcesses": true}
	for k, v := range want {
		if !reflect.DeepEqual(launches[0][k], v) {
			t.Errorf("launched with %s %v, want %v", k, launches[0][k], v)
		}
	}
	if got := requestsOf(f.terms.parent, "setBreakpoints"); len(got) != 0 {
		t.Errorf("the parent was sent breakpoints: %v", got)
	}
	// The parent's answer is read on its own goroutine, so it may land just
	// after the child has stopped.
	got := f.terms.parent.Answers()
	for deadline := time.Now().Add(30 * time.Second); len(got) == 0 && time.Now().Before(deadline); got = f.terms.parent.Answers() {
		time.Sleep(10 * time.Millisecond)
	}
	if len(got) != 1 || got[0].Command != "startDebugging" || got[0].Arguments["success"] != true {
		t.Errorf("startDebugging was answered %v", got)
	}
	child := requestsOf(f.terms.adapter, "launch")
	if len(child) != 1 || child[0]["__pendingTargetId"] != "t1" {
		t.Errorf("the child was launched with %v", child)
	}
	init := requestsOf(f.terms.adapter, "initialize")
	if len(init) != 1 || init[0]["adapterID"] != "pwa-node" || init[0]["supportsStartDebuggingRequest"] != true {
		t.Errorf("the child was introduced with %v", init)
	}

	s, err := f.g.session(started.Session)
	if err != nil {
		t.Fatal(err)
	}
	threads, err := s.threads(ctx)
	if err != nil || len(threads.Threads) != 2 || threads.Threads[0].ID != stop.Thread {
		t.Fatalf("threads %+v, %v", threads, err)
	}
	stack, err := s.stack(ctx, stop.Thread)
	if err != nil || len(stack.Frames) == 0 || stack.Frames[0].ID>>idBits != 1 {
		t.Fatalf("stack %+v, %v", stack, err)
	}
	scopes, err := s.scopes(ctx, stack.Frames[0].ID)
	if err != nil || len(scopes.Scopes) != 1 {
		t.Fatalf("scopes %+v, %v", scopes, err)
	}
	locals, err := s.variables(ctx, proto.DebugVariablesParams{Ref: scopes.Scopes[0].Ref})
	if err != nil || len(locals.Variables) != 3 || locals.Variables[1].Ref>>idBits != 1 {
		t.Fatalf("locals %+v, %v", locals, err)
	}
	if v, err := s.setVariable(ctx, proto.DebugSetVariableParams{Ref: scopes.Scopes[0].Ref, Name: "n", Value: "7"}); err != nil || v.Value != "7" {
		t.Errorf("set n: %+v, %v", v, err)
	}
	if v, err := s.evaluate(ctx, proto.DebugEvaluateParams{Frame: stack.Frames[0].ID, Expression: "n"}); err != nil || v.Value != "7" {
		t.Errorf("watch n: %+v, %v", v, err)
	}
	// js-debug numbers frames from 0: the top frame's id is 0 there, and
	// a frame still, not "none".
	if got := requestsOf(f.terms.adapter, "evaluate"); len(got) != 1 || got[0]["context"] != "hover" || got[0]["frameId"] != 0.0 {
		t.Errorf("evaluated with %v", got)
	}
	if _, err := s.stack(ctx, 2<<idBits|1); err == nil {
		t.Error("a thread of no child session was asked for")
	}
	if err := s.step(ctx, "next", stop.Thread); err != nil {
		t.Fatal(err)
	}
	if got := f.until(t, proto.DebugStopped); got.Line != 6 {
		t.Fatalf("after step over: %+v", got)
	}
	if err := s.step(ctx, "continue", stop.Thread); err != nil {
		t.Fatal(err)
	}
	end := f.until(t, proto.DebugEnded)
	if end.Error != "" || end.ExitCode == nil || *end.ExitCode != 0 {
		t.Errorf("ended %+v", end)
	}
}

// The child session answers the last continue and says the program's exit
// code, and then the parent says the program ended. Each comes on its own
// connection, and the parent's can reach the host first: the continue is
// still answered, and the session still ends with the exit code.
func TestTheChildsLastWordsAreReadBeforeTheSessionEnds(t *testing.T) {
	skipPipeRace(t)
	command := "node server.js"
	f := newFixture(t, command)
	ctx := context.Background()
	if _, err := f.g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(5)}); err != nil {
		t.Fatal(err)
	}
	started := f.start(t, command)
	stop := f.until(t, proto.DebugStopped)
	s, err := f.g.session(started.Session)
	if err != nil {
		t.Fatal(err)
	}
	f.terms.childLate.Store(true)
	if err := s.step(ctx, "continue", stop.Thread); err != nil {
		t.Fatalf("the last continue: %v", err)
	}
	end := f.until(t, proto.DebugEnded)
	if end.Error != "" || end.ExitCode == nil || *end.ExitCode != 0 {
		t.Errorf("ended %+v", end)
	}
}

// The program can run to its end before the parent has answered the
// launch's configurationDone: the session still ends as it should, after the
// child's last words, and not with the parent's start as an error.
func TestAProgramThatEndsBeforeTheParentIsConfiguredEndsAsItShould(t *testing.T) {
	skipPipeRace(t)
	command := "node server.js"
	f := newFixture(t, command)
	ctx := context.Background()
	if _, err := f.g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(5)}); err != nil {
		t.Fatal(err)
	}
	f.terms.parentUnconfigured = true
	started := f.start(t, command)
	stop := f.until(t, proto.DebugStopped)
	s, err := f.g.session(started.Session)
	if err != nil {
		t.Fatal(err)
	}
	f.terms.childLate.Store(true)
	if err := s.step(ctx, "continue", stop.Thread); err != nil {
		t.Fatalf("the last continue: %v", err)
	}
	end := f.until(t, proto.DebugEnded)
	if end.Error != "" || end.ExitCode == nil || *end.ExitCode != 0 {
		t.Errorf("ended %+v", end)
	}
}

// A breakpoint set while the program runs goes to the child session.
func TestABreakpointSetWhileRunningReachesTheChildSession(t *testing.T) {
	skipPipeRace(t)
	command := "npm run dev"
	f := newFixture(t, command)
	f.terms.adapter.Repeat = 1000
	ctx := context.Background()
	if _, err := f.g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(3)}); err != nil {
		t.Fatal(err)
	}
	f.start(t, command)
	f.until(t, proto.DebugStopped)
	if _, err := f.g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: at(3, 9)}); err != nil {
		t.Fatal(err)
	}
	sent := requestsOf(f.terms.adapter, "setBreakpoints")
	if len(sent) != 2 || len(sent[1]["breakpoints"].([]any)) != 2 {
		t.Errorf("the child has %v", sent)
	}
	if got := requestsOf(f.terms.parent, "setBreakpoints"); len(got) != 0 {
		t.Errorf("the parent was sent breakpoints: %v", got)
	}
}

// Without js-debug, a Node.js program is not started, and the error says how
// to install it; Adapters says the same.
func TestANodeProgramNeedsJSDebug(t *testing.T) {
	command := "node server.js"
	f := newFixture(t, command)
	f.g.d.JSDebug = func() ([]string, error) {
		return FindJSDebug("", func(string) (string, error) { return "", errors.New("no") })
	}
	_, err := f.g.Start(context.Background(), proto.DebugStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "r1", Command: command})
	var apiErr *proto.Error
	if !errors.As(err, &apiErr) || apiErr.Code != proto.CodeUnavailable {
		t.Fatalf("started: %v", err)
	}
	if len(f.terms.typed) != 0 {
		t.Errorf("typed %q", f.terms.typed)
	}
	if got := f.g.Adapters(); got.JSDebug != "" || got.NoJSDebug != err.Error() {
		t.Errorf("adapters %+v", got)
	}
	f.g.d.JSDebug = func() ([]string, error) { return []string{"node", "/opt/js-debug/src/dapDebugServer.js"}, nil }
	if got := f.g.Adapters(); got.JSDebug != "node /opt/js-debug/src/dapDebugServer.js" || got.NoJSDebug != "" {
		t.Errorf("adapters %+v", got)
	}
}

// One JavaScript test is debugged as its node --test or vitest configuration
// runs it, with the file and a pattern for its full name alone, and with the
// configuration's own reporter.
func TestDebuggingOneJSTest(t *testing.T) {
	skipPipeRace(t)
	f := newFixture(t, "go run .")
	runs := f.g.d.Runs.(fakeRuns)
	runs["node"] = proto.RunConfig{ID: "node", Name: "unit", Command: "node --import tsx --test --test-reporter=spec", Folder: "web"}
	runs["vitest"] = proto.RunConfig{ID: "vitest", Name: "vitest", Command: "npx vitest --reporter=dot", Folder: "web"}
	ctx := context.Background()
	at := func(id, file string, name ...string) proto.DebugStartTestParams {
		return proto.DebugStartTestParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: id, File: file, Name: name, Cols: 80, Rows: 24}
	}
	for _, p := range []proto.DebugStartTestParams{
		at("node", "web/a.test.ts"),
		at("node", "web/a.test.ts", "adds", ""),
		at("node", "../a.test.ts", "adds"),
		at("node", "web/a.test.ts", "adds\x1b[2J"),
		at("r1", "web/a.test.ts", "adds"),
		at("gone", "web/a.test.ts", "adds"),
	} {
		if _, err := f.g.StartTest(ctx, p); err == nil {
			t.Errorf("%+v was debugged", p)
		}
	}
	if _, err := f.g.StartTest(ctx, at("node", "web/src/a.test.ts", "sums", "adds one")); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.DebugEnded)
	launch := requestsOf(f.terms.parent, "launch")[0]
	if want := []any{"--import", "tsx", "--test", "--test-reporter=spec", "--test-name-pattern=^(?:sums adds one)$", "src/a.test.ts"}; !reflect.DeepEqual(launch["runtimeArgs"], want) || launch["runtimeExecutable"] != "node" || launch["cwd"] != filepath.Join(f.dir, "web") {
		t.Errorf("node --test launched with %v %v in %v", launch["runtimeExecutable"], launch["runtimeArgs"], launch["cwd"])
	}

	if _, err := f.g.StartTest(ctx, at("vitest", "web/a.test.ts", "adds")); err == nil {
		t.Error("vitest was debugged without being installed")
	}
	script := filepath.Join(f.dir, "web", "node_modules", "vitest", "vitest.mjs")
	os.MkdirAll(filepath.Dir(script), 0o755)
	os.WriteFile(script, nil, 0o644)
	f.terms.adapter = &fakedap.Adapter{Path: f.file, Lines: 20}
	if _, err := f.g.StartTest(ctx, at("vitest", "web/a.test.ts", "adds")); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.DebugEnded)
	launch = requestsOf(f.terms.parent, "launch")[0]
	if want := []any{script, "run", "--reporter=dot", "--testNamePattern=^(?:adds)$", "a.test.ts"}; !reflect.DeepEqual(launch["runtimeArgs"], want) {
		t.Errorf("vitest launched with %v", launch["runtimeArgs"])
	}
}

// jsDebugLocation is how js-debug v1.97 reads one resolveSourceMapLocations
// pattern before micromatch matches source map paths with it: forward
// slashes, then a backslash before each of []{}()!* in the part that is the
// launch's __workspaceFolder, compared folder by folder in any case. The rest
// of the pattern stays a glob.
func jsDebugLocation(pattern, workspaceFolder string) string {
	negated := strings.HasPrefix(pattern, "!")
	p := filepath.ToSlash(filepath.Clean(strings.TrimPrefix(pattern, "!")))
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '\\' })
	}
	folder, parts := split(workspaceFolder), split(p)
	n := 0
	for i := 0; i < len(folder) && i < len(parts) && strings.EqualFold(folder[i], parts[i]); i++ {
		n += len(parts[i]) + 1
	}
	if strings.HasPrefix(p, "/") {
		n++ // the leading slash FieldsFunc dropped
	}
	n = min(n, len(p))
	var b strings.Builder
	for _, r := range p[:n] {
		if strings.ContainsRune("[](){}!*", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	out := b.String() + p[n:]
	if negated {
		return "!" + out
	}
	return out
}

// jsDebugOutFilesFolder is the folder js-debug v1.97 walks for one outFiles
// pattern: the folders before the first part holding "*", taken as they
// are, not as a glob.
func jsDebugOutFilesFolder(pattern string) string {
	parts := strings.Split(filepath.ToSlash(pattern), "/")
	for i, part := range parts {
		if strings.Contains(part, "*") {
			return strings.Join(parts[:i], "/")
		}
	}
	return strings.Join(parts[:len(parts)-1], "/")
}

// A checkout whose folder has glob characters in its name still has its
// source maps found and allowed: js-debug walks outFiles from the folder as
// it is, and escapes the launch's __workspaceFolder in
// resolveSourceMapLocations. Without that folder, "(2)" in "app (2)" would
// be a glob group matching "app 2", and no TypeScript breakpoint would bind.
func TestAFolderWithGlobCharactersHasItsSourceMapsFound(t *testing.T) {
	for _, name := range []string{"app (2)", "[work]", "a{b}", "x!y"} {
		dir := filepath.Join(t.TempDir(), name)
		launch := jsDebug{launch: NodeLaunch{Program: "node", Args: []string{"dist/main.js"}}}.Launch(dir, dir)
		folder := filepath.ToSlash(dir)
		if got := jsDebugOutFilesFolder(launch["outFiles"].([]string)[0]); got != folder {
			t.Errorf("%s: outFiles walks %q, want %q", name, got, folder)
		}
		workspace, _ := launch["__workspaceFolder"].(string)
		escaped := strings.NewReplacer("(", `\(`, ")", `\)`, "[", `\[`, "]", `\]`, "{", `\{`, "}", `\}`, "!", `\!`).Replace(folder)
		if got := jsDebugLocation(launch["resolveSourceMapLocations"].([]string)[0], workspace); got != escaped+"/**" {
			t.Errorf("%s: source maps are allowed by %q, want %q", name, got, escaped+"/**")
		}
		if got := jsDebugLocation(launch["resolveSourceMapLocations"].([]string)[1], workspace); got != "!**/node_modules/**" {
			t.Errorf("%s: node_modules is left out by %q", name, got)
		}
	}
}

// skipPipeRace skips a test that reads and writes a child session's named
// pipe at once, under the race detector on Windows. dial wraps the pipe with
// os.NewFile, and Go's internal/poll tracks a file offset on it with no lock
// between Read and Write (FD.addOffset), which the detector reports. A pipe
// ignores the offset, so Flockdeck is not affected.
func skipPipeRace(t *testing.T) {
	t.Helper()
	if raceDetector && runtime.GOOS == "windows" {
		t.Skip("the standard library's offset on a pipe from os.NewFile races under -race on Windows")
	}
}
