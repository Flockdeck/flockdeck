package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/diskroom"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/internal/history"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

var git = gittest.Run

func TestMain(m *testing.M) {
	// No test runs npm or finds this machine's own Homebrew claude.
	npmPrefix = func() string { return "" }
	brewDirs = nil
	code := testiso.Main(m)
	gittest.RemoveTemplates()
	os.Exit(code)
}

type fakeTerm struct {
	id   string
	done chan struct{}
	code int
	spec term.Spec
	// typed is what was typed into it.
	typed chan string
}

func (f *fakeTerm) ID() string            { return f.id }
func (f *fakeTerm) PID() int              { return os.Getpid() }
func (f *fakeTerm) Done() <-chan struct{} { return f.done }
func (f *fakeTerm) ExitCode() int         { return f.code }
func (f *fakeTerm) Input(p []byte) error {
	f.typed <- string(p)
	return nil
}
func (f *fakeTerm) Close() error {
	select {
	case <-f.done:
	default:
		close(f.done)
	}
	return nil
}

type fakeTerms struct {
	mu      sync.Mutex // Start can run on a revive's goroutine
	started []*fakeTerm
	fail    error
}

func (f *fakeTerms) Start(s term.Spec) (Terminal, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	t := &fakeTerm{id: id.New(4), done: make(chan struct{}), spec: s, typed: make(chan string, 16)}
	f.mu.Lock()
	f.started = append(f.started, t)
	f.mu.Unlock()
	return t, nil
}

// launches is how many terminals were started, for a test that waits while
// a revive may start one.
func (f *fakeTerms) launches() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.started)
}

type oneProject struct{ root string }

func (p oneProject) Get(id string) (proto.Project, error) {
	return proto.Project{ID: id, Root: p.root}, nil
}
func (p oneProject) Checkout(proto.CheckoutParams) (string, error) { return p.root, nil }

type fixture struct {
	*Manager
	terms        *fakeTerms
	root, claude string
	events       []string
	// hosts are the managers opened since on the same state, as later hosts.
	hosts []*Manager
}

// written has every manager on the fixture's state write what it has still
// to write, as a host does when it stops, so that the next one reads it.
func (f *fixture) written() {
	f.flush()
	for _, m := range f.hosts {
		m.flush()
	}
}

// newFixture has a manager whose claude is a file that is never run: the
// terminals are fake, and its version is cached.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureAt(t, t.TempDir())
}

// newFixtureAt is newFixture with its project in root.
func newFixtureAt(t *testing.T, root string) *fixture {
	t.Helper()
	f := &fixture{terms: &fakeTerms{}, root: root, claude: t.TempDir()}
	t.Setenv("CLAUDE_CONFIG_DIR", f.claude)
	exe := filepath.Join(t.TempDir(), "claude")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{
		StateDir: t.TempDir(), Projects: oneProject{f.root}, Terminals: f.terms,
		Self: "/opt/flockdeck", Endpoint: "http://127.0.0.1:1/hook", Program: exe,
		Broadcast: func(e string, _ any) { f.events = append(f.events, e) },
		Log:       log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	m.version.exe, m.version.stamp, m.version.version = exe, stampOf(exe), "2.1.337 (Claude Code)"
	// Before the state folder is removed: a write may still be due.
	t.Cleanup(m.flush)
	f.Manager = m
	return f
}

func (f *fixture) start(t *testing.T, p proto.SessionStartParams) proto.Session {
	t.Helper()
	p.ProjectID = "p"
	s, err := f.Start(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *fixture) get(t *testing.T, id string) proto.Session {
	t.Helper()
	for _, s := range f.List() {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no session %s", id)
	return proto.Session{}
}

// Payloads as the hooks send them, replayed in order, with the status each
// leaves.
func TestReplayedHooksGiveTheStatus(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	if s.State != proto.StateStarting || s.Name != "Claude" {
		t.Fatalf("started as %+v", s)
	}
	inside, _ := json.Marshal(filepath.Join(f.root, "src", "a.go"))
	for i, step := range []struct {
		payload    string
		state      proto.SessionState
		waiting    proto.WaitKind
		tool       string
		background int
	}{
		{`{"hook_event_name":"SessionStart","source":"startup","session_id":"` + s.ID + `"}`, proto.StateIdle, "", "", 0},
		{`{"hook_event_name":"UserPromptSubmit","prompt":"Fix the address form\nplease"}`, proto.StateWorking, "", "", 0},
		{`{"hook_event_name":"PreToolUse","tool_name":"Edit"}`, proto.StateWorking, "", "Edit", 0},
		{`{"hook_event_name":"PermissionRequest","tool_name":"Edit"}`, proto.StateWaiting, proto.WaitPermission, "Edit", 0},
		{`{"hook_event_name":"Notification","notification_type":"permission_prompt"}`, proto.StateWaiting, proto.WaitPermission, "Edit", 0},
		{`{"hook_event_name":"PostToolUse","tool_name":"Edit","tool_input":{"file_path":` + string(inside) + `}}`, proto.StateWorking, "", "", 0},
		{`{"hook_event_name":"PreToolUse","tool_name":"AskUserQuestion"}`, proto.StateWaiting, proto.WaitQuestion, "AskUserQuestion", 0},
		{`{"hook_event_name":"PermissionDenied"}`, proto.StateWorking, "", "", 0},
		{`{"hook_event_name":"PreToolUse","tool_name":"ExitPlanMode"}`, proto.StateWaiting, proto.WaitPlan, "ExitPlanMode", 0},
		{`{"hook_event_name":"PostToolUseFailure","is_interrupt":true}`, proto.StateIdle, "", "", 0},
		{`{"hook_event_name":"PreCompact","trigger":"auto"}`, proto.StateIdle, "", "", 0},
		{`{"hook_event_name":"PreCompact","trigger":"manual"}`, proto.StateWorking, "", "", 0},
		{`{"hook_event_name":"SessionStart","source":"compact"}`, proto.StateWorking, "", "", 0},
		{`{"hook_event_name":"PostCompact","trigger":"manual"}`, proto.StateIdle, "", "", 0},
		{`{"hook_event_name":"UserPromptSubmit","prompt":"again"}`, proto.StateWorking, "", "", 0},
		{`{"hook_event_name":"SubagentStart","agent_id":"x"}`, proto.StateWorking, "", "", 1},
		{`{"hook_event_name":"Stop","background_tasks":[{"id":"x","status":"running"},{"id":"y","status":"completed"}]}`, proto.StateIdle, "", "", 1},
		{`{"hook_event_name":"Notification","notification_type":"idle_prompt"}`, proto.StateIdle, "", "", 1},
		{`{"hook_event_name":"SubagentStop","agent_id":"x"}`, proto.StateFinished, "", "", 0},
		{`{"hook_event_name":"SessionEnd"}`, proto.StateFinished, "", "", 0},
	} {
		e, err := parse([]byte(step.payload))
		if err != nil {
			t.Fatal(err)
		}
		f.Apply(s.ID, s.LaunchID, e)
		got := f.get(t, s.ID)
		if got.State != step.state || got.WaitingFor != step.waiting || got.Tool != step.tool || got.Background != step.background {
			t.Errorf("step %d %s: %s/%s/%q/%d", i, e.Name, got.State, got.WaitingFor, got.Tool, got.Background)
		}
	}
	got := f.get(t, s.ID)
	if !slices.Equal(got.FilesTouched, []string{"src/a.go"}) {
		t.Errorf("files %v", got.FilesTouched)
	}
	if got.Name != "Fix the address form" {
		t.Errorf("name %q", got.Name)
	}
	// /clear starts a conversation under a new id.
	f.Apply(s.ID, s.LaunchID, Event{Name: "SessionStart", Source: "clear", SessionID: "new-conversation"})
	if got := f.get(t, s.ID); got.ConversationID != "new-conversation" || got.ID != s.ID {
		t.Errorf("after clear: %+v", got)
	}
}

func TestHooksOfAnEarlierLaunchAreIgnored(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	again, err := f.Restart(context.Background(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.LaunchID == s.LaunchID || again.TermID == s.TermID {
		t.Fatal("not a new launch")
	}
	for _, launch := range []string{s.LaunchID, ""} {
		f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit"})
	}
	if got := f.get(t, s.ID); got.State != proto.StateStarting {
		t.Errorf("an old hook was applied: %s", got.State)
	}
	if slices.Contains(f.events, "session.exited") {
		t.Error("the replaced process was reported as an exit")
	}
}

func TestSettingsAndCommandLine(t *testing.T) {
	f := newFixture(t)
	p := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Prompt: "-n is a flag", Model: "opus", PermissionMode: "plan"}
	preview, err := f.Preview(p)
	if err != nil {
		t.Fatal(err)
	}
	s := f.start(t, p)
	spec := f.terms.started[0].spec
	// No folder is added: one outside the checkout makes claude ask at start
	// whether it is trusted, and nothing answers a helper.
	want := []string{"--session-id", s.ID, "--settings", f.settingsPath(s.ID), "--model", "opus", "--permission-mode", "plan", "--", "-n is a flag"}
	if !slices.Equal(spec.Argv[1:], want) {
		t.Errorf("argv %v", spec.Argv[1:])
	}
	shown := strings.ReplaceAll(preview.Command, "<new>", s.ID)
	for _, a := range want {
		if !strings.Contains(shown, a) && !strings.Contains(shown, quote(a)) {
			t.Errorf("the preview %q does not show %q", preview.Command, a)
		}
	}
	b, err := os.ReadFile(f.settingsPath(s.ID))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string
				Args    []string
			}
		}
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{`"Bash(flockdeck remote *)"`, `"PowerShell(flockdeck remote *)"`} {
		if !strings.Contains(string(b), rule) {
			t.Error("no deny rule", rule)
		}
	}
	if len(settings.Hooks) != len(hookEvents) || settings.Hooks["Stop"][0].Hooks[0].Command != "/opt/flockdeck" {
		t.Errorf("settings %s", b)
	}
	if strings.Contains(string(b), f.hookToken) {
		t.Error("the token is in the settings file")
	}
	if !slices.Contains(spec.Env, envToken+"="+f.hookToken) || !slices.Contains(spec.Env, envLaunch+"="+s.LaunchID) {
		t.Error("the hooks are not given the token and launch")
	}
	// Nothing was written into the project or the user's Claude folder.
	for _, dir := range []string{f.root, f.claude} {
		if all, _ := os.ReadDir(dir); len(all) != 0 {
			t.Errorf("%s was written to", dir)
		}
	}
	for _, bad := range []proto.SessionStartParams{
		{Model: "--dangerously-skip-permissions"}, {PermissionMode: "nope"}, {Images: []string{f.root}}, {Name: "a\nb"},
	} {
		if _, err := f.Preview(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// Caller is all that stands between the spawn tools and a process that has
// the hook token: only the launch a running session was started with is a
// caller. And RunningIn, which keeps a worktree with a live session in it from
// being removed, sees the session from the folder or any above it, however
// the path is written, and not once it has exited.
func TestOnlyALiveLaunchIsACallerOrRunsInAFolder(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{Name: "one"})
	if got, err := f.Caller(s.ID, s.LaunchID); err != nil || got.ID != s.ID {
		t.Fatalf("the session's own launch: %+v, %v", got, err)
	}
	for name, c := range map[string][2]string{
		"no launch":      {s.ID, ""},
		"another launch": {s.ID, s.LaunchID + "x"},
		"no session":     {"nobody", s.LaunchID},
	} {
		if _, err := f.Caller(c[0], c[1]); apitest.CodeOf(err) != proto.CodeForbidden {
			t.Errorf("%s: %v", name, err)
		}
	}
	under := filepath.Dir(f.root)
	for _, dir := range []string{f.root, under, strings.ToUpper(f.root[:1]) + f.root[1:] + string(filepath.Separator)} {
		if !f.RunningIn(dir) {
			t.Errorf("not running in %s", dir)
		}
	}
	if runtime.GOOS == "windows" {
		if dir := strings.ToLower(f.root); !f.RunningIn(dir) {
			t.Errorf("not running in %s", dir)
		}
	}
	if other := t.TempDir(); f.RunningIn(other) || f.RunningIn(f.root+"x") {
		t.Error("running in a folder it is not in")
	}

	f.terms.started[0].Close()
	deadline := time.Now().Add(5 * time.Second)
	for f.get(t, s.ID).State != proto.StateExited {
		if time.Now().After(deadline) {
			t.Fatal("the exit was not seen")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := f.Caller(s.ID, s.LaunchID); apitest.CodeOf(err) != proto.CodeForbidden {
		t.Errorf("an exited session's launch: %v", err)
	}
	if f.RunningIn(f.root) {
		t.Error("an exited session still runs in its folder")
	}

	// After a restart of the host a session is listed with no launch and no
	// state until it is started again; an empty launch is no caller.
	live := f.start(t, proto.SessionStartParams{Name: "two"})
	f.written()
	again, err := New(f.o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := again.Caller(live.ID, ""); apitest.CodeOf(err) != proto.CodeForbidden {
		t.Errorf("a session from before a restart, with no launch: %v", err)
	}
}

func TestExitEndAndRestartOfTheHost(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{Name: "one"})
	proc := f.terms.started[0]
	proc.code = 3
	proc.Close()
	deadline := time.Now().Add(5 * time.Second)
	for f.get(t, s.ID).State != proto.StateExited {
		if time.Now().After(deadline) {
			t.Fatal("the exit was not seen")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := f.get(t, s.ID); got.ExitCode == nil || *got.ExitCode != 3 {
		t.Errorf("exit code %v", got.ExitCode)
	}
	second := f.start(t, proto.SessionStartParams{Name: "two"})

	f.written()
	again, err := New(f.o)
	if err != nil {
		t.Fatal(err)
	}
	list := again.List()
	if len(list) != 2 || list[0].State != proto.StateUnknown || list[0].TermID != "" || list[1].Name != "two" {
		t.Fatalf("after a host restart: %+v", list)
	}

	if err := f.End(second.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.terms.started[1].done:
	default:
		t.Error("the process was not closed")
	}
	if len(f.List()) != 1 {
		t.Error("still listed")
	}
	if _, err := os.Stat(f.settingsPath(second.ID)); err == nil {
		t.Error("its settings were left")
	}
}

func TestNewBranchMakesAWorktreeAndKeepsItWhenTheStartFails(t *testing.T) {
	f := newFixture(t)
	root := filepath.Join(t.TempDir(), "shop")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q")
	git(t, root, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, root, "branch", "taken")
	f.o.Projects = oneProject{root}

	_, err := f.Start(context.Background(), proto.SessionStartParams{NewBranch: "taken"})
	var e *proto.Error
	if !errors.As(err, &e) || e.Message != "a branch with this name already exists" {
		t.Errorf("an existing branch: %v", err)
	}
	s := f.start(t, proto.SessionStartParams{NewBranch: "retry"})
	if s.Checkout == root || s.Name != "retry" || f.terms.started[0].spec.Dir != s.Checkout {
		t.Errorf("%+v", s)
	}
	f.terms.fail = errors.New("no pty")
	_, err = f.Start(context.Background(), proto.SessionStartParams{NewBranch: "second"})
	if !errors.As(err, &e) || e.Code != proto.CodeClaude || !strings.Contains(e.Detail, "no pty") {
		t.Fatalf("%v", err)
	}
	kept := e.Detail[strings.LastIndex(e.Detail, " at ")+4:]
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("the worktree was not kept: %v", err)
	}
	if len(f.List()) != 1 {
		t.Error("a failed start was listed")
	}
}

func TestTheHookCommandReachesTheReceiverOnlyWithTheToken(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	ts := httptest.NewServer(f)
	defer ts.Close()
	args := []string{"--endpoint", ts.URL, "--session", s.ID}
	send := func(token, launch string) proto.SessionState {
		t.Setenv(envToken, token)
		t.Setenv(envLaunch, launch)
		RunHook(context.Background(), args, strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`), io.Discard)
		return f.get(t, s.ID).State
	}
	if got := send("wrong", s.LaunchID); got != proto.StateStarting {
		t.Errorf("without the token: %s", got)
	}
	if got := send(f.hookToken, s.LaunchID); got != proto.StateWorking {
		t.Errorf("with it: %s", got)
	}
	res, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("GET: %d", res.StatusCode)
	}
	// A host that has gone is not an error.
	ts.Close()
	send(f.hookToken, s.LaunchID)
}

// A Claude Code that posts hook events itself is given posted hooks, which
// reach the host as the command's posts do; the held permission hook stays a
// command, which can wait for a device's answer.
func TestPostedHooksReachTheHostWithTheLaunchsToken(t *testing.T) {
	f := newFixture(t)
	f.goos, f.version.version = "windows", "2.1.345 (Claude Code)"
	s := f.start(t, proto.SessionStartParams{})
	b, err := os.ReadFile(f.settingsPath(s.ID))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]struct{ Hooks []hook }
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatal(err)
	}
	if h := settings.Hooks["PermissionRequest"][0].Hooks[0]; h.Type != "command" || !slices.Contains(h.Args, "--hold") {
		t.Errorf("the held hook is %+v", h)
	}
	post := settings.Hooks["UserPromptSubmit"][0].Hooks[0]
	if post.Type != "http" || post.URL != "http://127.0.0.1:1/hook?session="+s.ID || strings.Contains(string(b), f.hookToken) {
		t.Fatalf("the posted hook is %+v", post)
	}
	// Post as Claude Code does: the headers' variables from the launch's
	// environment, and only those allowed.
	env := map[string]string{}
	for _, kv := range f.terms.started[0].spec.Env {
		if name, value, _ := strings.Cut(kv, "="); slices.Contains(post.AllowedEnvVars, name) {
			env[name] = value
		}
	}
	ts := httptest.NewServer(f)
	defer ts.Close()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"?session="+s.ID, strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range post.Headers {
		req.Header.Set(name, os.Expand(value, func(v string) string { return env[v] }))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent || f.get(t, s.ID).State != proto.StateWorking {
		t.Errorf("the post answered %d and left the session %s", res.StatusCode, f.get(t, s.ID).State)
	}
}

func TestStatsCountTheTreeOfThisProcess(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("no figures here")
	}
	f := newFixture(t)
	f.start(t, proto.SessionStartParams{})
	first := f.Stats().Stats
	if len(first) != 1 || first[0].Memory <= 0 || first[0].CPUPercent != nil {
		t.Fatalf("%+v", first)
	}
	f.stats.at = f.stats.at.Add(-2 * time.Second)
	if second := f.Stats().Stats; second[0].CPUPercent == nil {
		t.Errorf("no CPU figure: %+v", second)
	}
}

func TestEnvironmentDropsTheOuterSession(t *testing.T) {
	inherited := []string{
		"CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_PID",
		"CLAUDE_CODE_CHILD_NOTES_DIR", "CLAUDE_CODE_SESSION_ATTENDED",
		"CLAUDE_CODE_STARTER_READS_FOLDER_SETTINGS", "CLAUDE_CODE_EXECPATH",
		"CLAUDE_EFFORT", "AI_AGENT",
	}
	kept := []string{
		"ANTHROPIC_API_KEY=k", "ANTHROPIC_BASE_URL=u", "CLAUDE_CONFIG_DIR=d",
		"CLAUDE_CODE_OAUTH_TOKEN=o", "CLAUDE_CODE_USE_BEDROCK=1",
	}
	env := environment([]string{"CLAUDECODE=1", "PATH=x", envToken + "=old"}, "linux")
	if !slices.Equal(env, []string{"PATH=x", "TERM=xterm-256color", "COLORTERM=truecolor"}) {
		t.Errorf("env %v", env)
	}
	base := slices.Clone(kept)
	for _, name := range inherited {
		base = append(base, name+"=x")
	}
	for _, goos := range []string{"linux", "windows"} {
		env := environment(base, goos)
		for _, name := range inherited {
			if slices.Contains(env, name+"=x") {
				t.Errorf("%s: %s was passed on", goos, name)
			}
		}
		for _, kv := range kept {
			if !slices.Contains(env, kv) {
				t.Errorf("%s: %s was dropped", goos, kv)
			}
		}
	}
}

type modelProject struct {
	oneProject
	model string
}

func (p modelProject) Get(id string) (proto.Project, error) {
	return proto.Project{ID: id, Root: p.root, Model: p.model}, nil
}

func TestSessionTakesTheProjectsKeysAndModel(t *testing.T) {
	f := newFixture(t)
	t.Setenv("ANTHROPIC_API_KEY", "from-the-host")
	f.o.Projects = modelProject{oneProject{f.root}, "haiku"}
	f.o.Keys = func(string) []string { return []string{"ANTHROPIC_API_KEY=from-the-store"} }
	f.start(t, proto.SessionStartParams{})
	spec := f.terms.started[0].spec
	var keys []string
	for _, kv := range spec.Env {
		if strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") {
			keys = append(keys, kv)
		}
	}
	if !slices.Equal(keys, []string{"ANTHROPIC_API_KEY=from-the-store"}) {
		t.Fatalf("env %v", keys)
	}
	if i := slices.Index(spec.Argv, "--model"); i < 0 || spec.Argv[i+1] != "haiku" {
		t.Fatalf("argv %v", spec.Argv)
	}
	if strings.Contains(strings.Join(spec.Argv, " "), "from-the-store") {
		t.Fatalf("key on the command line: %v", spec.Argv)
	}
}

type fakeTeam struct{ finals []string }

func (f *fakeTeam) Role(id string) (proto.AgentRole, bool) {
	switch id {
	case "manager":
		return proto.AgentRole{ID: id, MaySpawn: true, Briefing: "Delegate."}, true
	case "worker":
		return proto.AgentRole{ID: id, Briefing: "Work."}, true
	case "reviewer":
		return proto.AgentRole{ID: id, Model: "haiku"}, true
	}
	return proto.AgentRole{}, false
}
func (f *fakeTeam) Event(s proto.Session, final string) {
	if s.State == proto.StateFinished {
		f.finals = append(f.finals, final)
	}
}
func (f *fakeTeam) Handover(string) string { return "an answer" }

func TestOnlySpawningRolesGetTheTools(t *testing.T) {
	f := newFixture(t)
	team := &fakeTeam{}
	f.o.Team = team
	f.start(t, proto.SessionStartParams{RoleID: "manager"})
	w := f.start(t, proto.SessionStartParams{RoleID: "worker"})
	lead, worker := f.terms.started[0].spec.Argv, f.terms.started[1].spec.Argv
	if !slices.Contains(lead, "--mcp-config") || slices.Contains(worker, "--mcp-config") {
		t.Fatalf("lead %v\nworker %v", lead, worker)
	}
	if i := slices.Index(worker, "--append-system-prompt"); i < 0 || worker[i+1] != "Work." {
		t.Fatalf("worker %v", worker)
	}
	config, err := os.ReadFile(lead[slices.Index(lead, "--mcp-config")+1])
	if err != nil || !strings.Contains(string(config), `/spawn"`) || strings.Contains(string(config), f.Token()) {
		t.Fatalf("%s %v", config, err)
	}

	launch := f.get(t, w.ID).LaunchID
	post := func(event string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, HookPath+"?session="+w.ID, strings.NewReader(event))
		r.Header.Set("Authorization", "Bearer "+f.Token())
		r.Header.Set("Flockdeck-Launch", launch)
		rec := httptest.NewRecorder()
		f.ServeHTTP(rec, r)
		return rec
	}
	if rec := post(`{"hook_event_name":"UserPromptSubmit","prompt":"go"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"additionalContext":"an answer"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	post(`{"hook_event_name":"Stop","last_assistant_message":"all done"}`)
	if !slices.Equal(team.finals, []string{"all done"}) {
		t.Fatalf("finals %v", team.finals)
	}
	if _, err := f.Start(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, RoleID: "nope"}); err == nil {
		t.Fatal("started with a role that is not there")
	}
}

func TestTheModeTheSessionIsInNowIsKept(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{PermissionMode: "bypassPermissions"})
	launch := f.get(t, s.ID).LaunchID
	for _, c := range []struct{ payload, want string }{
		{`{"hook_event_name":"UserPromptSubmit","permission_mode":"plan"}`, "plan"},
		{`{"hook_event_name":"PreToolUse","tool_name":"Edit"}`, "plan"},
		{`{"hook_event_name":"PreToolUse","permission_mode":"nonsense"}`, "plan"},
	} {
		e, err := parse([]byte(c.payload))
		if err != nil {
			t.Fatal(err)
		}
		f.Apply(s.ID, launch, e)
		if got := f.get(t, s.ID).Mode; got != c.want {
			t.Fatalf("%s: mode %q", c.payload, got)
		}
	}
}

func TestAPromptIsRefusedForTheRightReason(t *testing.T) {
	f := newFixture(t)
	for prompt, want := range map[string]string{
		"a\x00b":                         "NUL",
		strings.Repeat("a", maxPrompt+1): "over",
	} {
		if _, err := f.Preview(proto.SessionStartParams{Prompt: prompt}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

type statesTeam struct {
	fakeTeam
	states map[string]proto.SessionState
}

func (f *statesTeam) Event(s proto.Session, final string) {
	f.fakeTeam.Event(s, final)
	f.states[s.ID] = s.State
}

// A helper ended by the user must not stay "working" in the team's tree.
func TestEndingASessionTellsTheTeam(t *testing.T) {
	f := newFixture(t)
	team := &statesTeam{states: map[string]proto.SessionState{}}
	f.o.Team = team
	s := f.start(t, proto.SessionStartParams{RoleID: "worker"})
	f.Apply(s.ID, f.get(t, s.ID).LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	if team.states[s.ID] != proto.StateWorking {
		t.Fatalf("team saw %q", team.states[s.ID])
	}
	if err := f.End(s.ID); err != nil {
		t.Fatal(err)
	}
	if team.states[s.ID] != proto.StateExited {
		t.Fatalf("after end the team saw %q", team.states[s.ID])
	}
}

// A name is shown in the session list and on devices, so it holds nothing a
// screen would not show.
func TestNamesHoldNoHiddenCharacters(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	for _, name := range []string{"pay‮exe.txt", "red \x1b[31mname", "a\rb", "zero​width"} {
		if _, err := f.Rename(s.ID, name); err == nil {
			t.Errorf("renamed to %q", name)
		}
		if _, err := f.Preview(proto.SessionStartParams{Name: name}); err == nil {
			t.Errorf("a start named %q was let through", name)
		}
	}
	f.Apply(s.ID, f.get(t, s.ID).LaunchID, Event{Name: "UserPromptSubmit", Prompt: "fix‮ the\tbuild\nand more"})
	if got := f.get(t, s.ID).Name; got != "fix the build" {
		t.Fatalf("named from the prompt as %q", got)
	}
	if got, err := f.Rename(s.ID, "café ☕ 修正"); err != nil || got.Name != "café ☕ 修正" {
		t.Fatalf("a plain name was refused: %v", err)
	}
}

// A pin is told to every device and kept for the next host.
func TestAPinIsToldAndKept(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	f.events = nil
	if got, err := f.Pin(s.ID, true); err != nil || !got.Pinned {
		t.Fatalf("Pin = %+v, %v", got, err)
	}
	if !slices.Contains(f.events, "session.changed") {
		t.Errorf("events %v", f.events)
	}
	f.written()
	m, err := New(Options{StateDir: f.o.StateDir, Log: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.List(); len(got) != 1 || !got[0].Pinned {
		t.Errorf("after a restart %+v", got)
	}
	if _, err := f.Pin("gone", true); err == nil {
		t.Error("pinned a session that is not there")
	}
}

// A change is written a moment later, with the others made meanwhile, not as
// it happens under the lock; a stop writes what is still waiting.
func TestAStopWritesTheChangesStillWaiting(t *testing.T) {
	f := newFixture(t)
	f.saveEvery = time.Hour
	s := f.start(t, proto.SessionStartParams{})
	if _, err := f.Pin(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.savedPath()); err == nil {
		t.Fatal("sessions.json was written at once")
	}
	f.Stop()
	m, err := New(Options{StateDir: f.o.StateDir, Log: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.List(); len(got) != 1 || !got[0].Pinned {
		t.Errorf("after the stop %+v", got)
	}
}

// heldLog is a log the test reads while the manager writes to it.
type heldLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *heldLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *heldLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A save the disk had no room for is written again once there is room, with
// no other change to ask for it and no restart, and the run of failures is
// said once.
func TestASaveTheDiskRefusedIsWrittenOnceThereIsRoom(t *testing.T) {
	f := newFixture(t)
	f.saveEvery, f.retryEvery = time.Hour, 20*time.Millisecond
	// One log, as the host has: the manager's and the watch's lines go to it.
	logs := &heldLog{}
	f.o.Log = log.New(logs, "", 0)
	f.o.Disk = diskroom.New(f.o.StateDir, f.o.Log)
	var mu sync.Mutex
	var told []proto.HostNotice
	f.o.Disk.Tell(func(n proto.HostNotice) { mu.Lock(); told = append(told, n); mu.Unlock() })
	room, tries := false, 0
	f.saveFile = func(path string, v any) error {
		mu.Lock()
		defer mu.Unlock()
		tries++
		if !room {
			return &fs.PathError{Op: "write", Path: path, Err: api.ErrDiskFull}
		}
		return statefile.Save(path, v)
	}
	s := f.start(t, proto.SessionStartParams{})
	if _, err := f.Pin(s.ID, true); err != nil {
		t.Fatal(err)
	}
	f.flush()
	waitFor(t, "four tries", func() bool { mu.Lock(); defer mu.Unlock(); return tries >= 4 })
	mu.Lock()
	room = true
	mu.Unlock()
	waitFor(t, "the save", func() bool { _, err := os.Stat(f.savedPath()); return err == nil })

	m, err := New(Options{StateDir: f.o.StateDir, Log: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.List(); len(got) != 1 || !got[0].Pinned {
		t.Errorf("once there was room: %+v", got)
	}
	// Room again is said after the save, on the retry's own goroutine.
	waitFor(t, "room again logged", func() bool { return strings.Count(logs.String(), "\n") >= 2 })
	if got := logs.String(); strings.Count(got, "\n") != 2 || !strings.Contains(got, "is full") {
		t.Errorf("logged %d lines, want the full disk and room again:\n%s", strings.Count(got, "\n"), got)
	}
	waitFor(t, "room again told", func() bool { mu.Lock(); defer mu.Unlock(); return len(told) >= 2 })
	mu.Lock()
	defer mu.Unlock()
	if told[0].Kind != proto.NoticeDiskFull || told[0].Message == "" || told[len(told)-1].Message != "" {
		t.Errorf("told %+v, want the full disk and then room again", told)
	}
}

// The files a session touched only grow, so session.changed carries them
// only when there are more.
func TestTheFilesTouchedGoOutOnlyWhenTheyGrow(t *testing.T) {
	f := newFixture(t)
	var sent []proto.Session
	f.o.Broadcast = func(e string, data any) {
		if s, ok := data.(proto.Session); ok && e == "session.changed" {
			sent = append(sent, s)
		}
	}
	team := &fakeTeam{}
	f.o.Team = team
	s := f.start(t, proto.SessionStartParams{})
	edit := Event{Name: "PostToolUse", ToolName: "Edit", ToolInput: input{FilePath: filepath.Join(f.root, "a.go")}}
	f.Apply(s.ID, s.LaunchID, Event{Name: "PreToolUse", ToolName: "Edit"})
	f.Apply(s.ID, s.LaunchID, edit)
	f.Apply(s.ID, s.LaunchID, Event{Name: "Stop"})
	if len(sent) < 3 {
		t.Fatalf("sent %d changes", len(sent))
	}
	last := sent[len(sent)-3:]
	if last[0].FilesTouched != nil || !slices.Equal(last[1].FilesTouched, []string{"a.go"}) || last[2].FilesTouched != nil {
		t.Errorf("files sent: %q, %q, %q", last[0].FilesTouched, last[1].FilesTouched, last[2].FilesTouched)
	}
	if got := f.get(t, s.ID).FilesTouched; !slices.Equal(got, []string{"a.go"}) {
		t.Errorf("the session lists %q", got)
	}
}

// The New session form shows the preview as the command that will run.
func TestThePreviewTakesTheRolesModel(t *testing.T) {
	f := newFixture(t)
	f.o.Team = &fakeTeam{}
	p := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, RoleID: "reviewer"}
	preview, err := f.Preview(p)
	if err != nil {
		t.Fatal(err)
	}
	f.start(t, p)
	argv := f.terms.started[0].spec.Argv
	if i := slices.Index(argv, "--model"); i < 0 || argv[i+1] != "haiku" {
		t.Fatalf("started with %v", argv)
	}
	if !strings.Contains(preview.Command, "--model haiku") {
		t.Fatalf("the preview %q is not what ran: %v", preview.Command, argv)
	}
	p.RoleID = "nope"
	if _, err := f.Preview(p); err == nil {
		t.Fatal("previewed a role that is not there")
	}
}

// The effort a session starts with is passed to claude, shown in the preview
// and kept for a restart. A value claude does not know is refused.
func TestEffortIsPassedAndKeptForARestart(t *testing.T) {
	f := newFixture(t)
	p := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Effort: "high"}
	// An older claude may not have --effort.
	if _, err := f.Start(context.Background(), p); err == nil || !strings.Contains(err.Error(), "2.1.341") {
		t.Fatalf("started with --effort on 2.1.337: %v", err)
	}
	f.version.version = "2.1.341 (Claude Code)"
	preview, err := f.Preview(p)
	if err != nil || !strings.Contains(preview.Command, "--effort high") {
		t.Fatalf("%+v %v", preview, err)
	}
	s := f.start(t, p)
	if s.Effort != "high" {
		t.Errorf("the session does not say its effort: %+v", s)
	}
	if _, err := f.Restart(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	for i, started := range f.terms.started {
		argv := started.spec.Argv
		if j := slices.Index(argv, "--effort"); j < 0 || argv[j+1] != "high" {
			t.Errorf("launch %d: %v", i, argv)
		}
	}
	p.Effort = "extreme"
	if _, err := f.Start(context.Background(), p); err == nil {
		t.Error("started with an effort claude does not have")
	}
}

// The New session form showed a command with --effort that Start then refused
// on an older Claude Code; the preview now says so beside the command.
func TestThePreviewSaysWhatStartWouldRefuse(t *testing.T) {
	f := newFixture(t) // 2.1.337, older than the options need
	p := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Effort: "high"}
	got, err := f.Preview(p)
	if err != nil || !strings.Contains(got.Command, "--effort high") || !strings.Contains(got.Note, "needs Claude Code 2.1.341") {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := f.Start(context.Background(), p); err == nil || !strings.Contains(err.Error(), got.Note) {
		t.Fatalf("start refused otherwise: %v", err)
	}
	if got, _ := f.Preview(proto.SessionStartParams{CheckoutParams: p.CheckoutParams}); got.Note != "" {
		t.Fatalf("a note without an effort: %q", got.Note)
	}
	f.version.version = "2.1.341 (Claude Code)"
	if got, _ := f.Preview(p); got.Note != "" {
		t.Fatalf("a note for a new enough Claude: %q", got.Note)
	}
}

// After `claude update` replaced the program at the same path, an effort
// level or a fork was refused until the host restarted, because the version
// read at the first start was kept for that path.
func TestAnUpdatedClaudeIsReadAgain(t *testing.T) {
	f := newFixture(t) // 2.1.337, older than the options need
	p := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Effort: "high"}
	if _, err := f.Start(context.Background(), p); err == nil {
		t.Fatal("an effort level was passed to 2.1.337")
	}
	f.version.read = func(context.Context, string) (string, error) { return "2.1.341 (Claude Code)", nil }
	if err := os.WriteFile(f.o.Program, []byte("updated"), 0o755); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(f.o.Program, later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Start(context.Background(), p); err != nil {
		t.Fatalf("the updated Claude Code was not read again: %v", err)
	}
}

// slowTerm finishes a moment after Close returns, as a host terminal does
// while it reads the last of the output; its exit code is known only then.
type slowTerm struct{ *fakeTerm }

func (s slowTerm) Close() error {
	go func() {
		time.Sleep(50 * time.Millisecond)
		s.fakeTerm.Close()
	}()
	return nil
}

func (s slowTerm) ExitCode() int {
	select {
	case <-s.done:
		return s.code
	default:
		return -1
	}
}

type slowTerms struct{ fakeTerms }

func (f *slowTerms) Start(s term.Spec) (Terminal, error) {
	t, _ := f.fakeTerms.Start(s)
	t.(*fakeTerm).code = 3
	return slowTerm{t.(*fakeTerm)}, nil
}

// End read the exit code as Close returned, before the terminal had it, so
// an ended session always said -1.
func TestEndReportsTheExitCode(t *testing.T) {
	f := newFixture(t)
	f.o.Terminals = &slowTerms{}
	var exited []proto.SessionExited
	f.o.Broadcast = func(_ string, data any) {
		if e, ok := data.(proto.SessionExited); ok {
			exited = append(exited, e)
		}
	}
	s := f.start(t, proto.SessionStartParams{})
	if err := f.End(s.ID); err != nil {
		t.Fatal(err)
	}
	if len(exited) != 1 || exited[0].ExitCode != 3 || !exited[0].Ended {
		t.Fatalf("exited %+v", exited)
	}
}

type kept struct {
	dir, rel string
	by       proto.HistoryAuthor
}

type fakeHistory struct{ got []kept }

func (h *fakeHistory) Record(dir, rel string, by proto.HistoryAuthor) {
	h.got = append(h.got, kept{dir, rel, by})
}

func (h *fakeHistory) ShellStarted(string, string, string, proto.HistoryAuthor) {}
func (h *fakeHistory) ShellEnded(string, string, string)                        {}

// The history keeps a file before an edit tool changes it, with no writer,
// and after, by the session; other tools and files outside the checkout are
// not its business.
func TestEditToolsAreKeptInTheHistory(t *testing.T) {
	f := newFixture(t)
	h := &fakeHistory{}
	f.o.History = h
	s := f.start(t, proto.SessionStartParams{})
	inside, _ := json.Marshal(filepath.Join(f.root, "src", "a.go"))
	outside, _ := json.Marshal(filepath.Join(t.TempDir(), "b.go"))
	for _, p := range []string{
		`{"hook_event_name":"UserPromptSubmit","prompt":"Tidy the form"}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{"file_path":` + string(inside) + `}}`,
		`{"hook_event_name":"PostToolUse","tool_name":"Write","tool_input":{"file_path":` + string(inside) + `}}`,
		`{"hook_event_name":"PostToolUse","tool_name":"Read","tool_input":{"file_path":` + string(inside) + `}}`,
		`{"hook_event_name":"PostToolUse","tool_name":"Edit","tool_input":{"file_path":` + string(outside) + `}}`,
	} {
		e, err := parse([]byte(p))
		if err != nil {
			t.Fatal(err)
		}
		f.Apply(s.ID, s.LaunchID, e)
	}
	want := []kept{
		{f.root, "src/a.go", proto.HistoryAuthor{}},
		{f.root, "src/a.go", proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Tidy the form"}},
	}
	if !slices.Equal(h.got, want) {
		t.Errorf("kept %+v", h.got)
	}
}

// Through the hooks: a file a session's Bash call wrote, which the watcher
// finds afterwards, is credited to the session.
func TestABashCallsChangesAreCreditedToItsSession(t *testing.T) {
	f := newFixture(t)
	store, err := history.OpenDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := history.NewFakeSource()
	book := history.Open(history.Options{Store: store, Source: src, Now: time.Now, Limits: func() history.Limits {
		return history.Limits{Age: time.Hour, Bytes: 1 << 30}
	}})
	f.o.History = book
	s := f.start(t, proto.SessionStartParams{})
	apply := func(p string) {
		t.Helper()
		e, err := parse([]byte(p))
		if err != nil {
			t.Fatal(err)
		}
		f.Apply(s.ID, s.LaunchID, e)
	}
	apply(`{"hook_event_name":"UserPromptSubmit","prompt":"Rename the module"}`)
	apply(`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":"sed -i s/a/b/ go.mod"}}`)
	src.Put(f.root, "go.mod", []byte("module b"))
	src.Touch(f.root, "go.mod", time.Now())
	apply(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":"sed -i s/a/b/ go.mod"}}`)
	book.Changed(f.root, []string{"go.mod"})
	v := book.File(f.root, "go.mod")
	if want := (proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Rename the module"}); len(v) != 1 || v[0].By != want {
		t.Errorf("versions %+v, want one by %+v", v, want)
	}
}

// A tool call's id is kept by the host for each shell command, so it is
// clipped like every other string of a payload.
func TestParseClipsTheToolCallID(t *testing.T) {
	e, err := parse([]byte(`{"hook_event_name":"PreToolUse","tool_use_id":"` + strings.Repeat("a", 10*maxString) + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.ToolUseID) > maxString+8 {
		t.Errorf("id kept at %d bytes", len(e.ToolUseID))
	}
}

// A damaged sessions.json is moved aside, kept, and the host starts with no
// sessions.
func TestADamagedSessionsFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	movedAside := statefiletest.Damage(t, filepath.Join(dir, "sessions.json"))
	m, err := New(Options{StateDir: dir, Log: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.List(); len(got) != 0 {
		t.Errorf("sessions %v", got)
	}
	movedAside()
}

// A missing claude says what to do next: install it, and restart only when
// it is installed somewhere the host's PATH does not have.
func TestAMissingClaudeSaysToInstallIt(t *testing.T) {
	f := newFixture(t)
	f.o.Program = filepath.Join(t.TempDir(), "no-claude-here")
	_, err := f.program(context.Background())
	var e *proto.Error
	if !errors.As(err, &e) || e.Code != proto.CodeClaude || e.Message != "Claude Code was not found. "+NotFoundFix {
		t.Fatalf("program() = %v", err)
	}
}

// Installed by the native installer after the host started, claude is in
// ~/.local/bin, which the host's PATH does not have: it is found there.
func TestClaudeIsFoundInTheInstallersFolderOffThePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", t.TempDir())
	if _, err := findProgram(""); err == nil {
		t.Fatal("found a claude with none installed")
	}
	file := "claude"
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	want := filepath.Join(home, ".local", "bin", file)
	if err := os.MkdirAll(filepath.Dir(want), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := findProgram(""); err != nil || got != want {
		t.Errorf("findProgram = %q, %v; want %q", got, err, want)
	}
	// Only the default name is looked for there.
	if _, err := findProgram("other-claude"); err == nil {
		t.Error("another program name was looked for in the installer's folder")
	}
}

// Repos with a new branch starts the session in a worktree set of the project
// folder, and the session counts as running in each of the set's worktrees,
// which keeps them from removal; a session in the project folder does not
// keep a worktree made inside it. The session names the set's worktrees in
// the order of the repositories' paths, as a helper's are, whatever order they
// were named in, and still does after a restart.
func TestASessionInAWorktreeSetRunsInEachOfItsWorktrees(t *testing.T) {
	f := newFixture(t)
	root := gittest.MultiRepo(t)
	f.o.Projects = oneProject{root}
	beside, err := vcs.NewWorktree(context.Background(), filepath.Join(root, "web"), "topic")
	if err != nil {
		t.Fatal(err)
	}
	plain := f.start(t, proto.SessionStartParams{Name: "in the folder"})
	if f.RunningIn(beside) {
		t.Error("a session in the project folder keeps a worktree inside it")
	}

	s := f.start(t, proto.SessionStartParams{NewBranch: "login", Repos: []string{"web", "api"}})
	if s.Checkout != root+"-login" || f.terms.started[1].spec.Dir != s.Checkout {
		t.Fatalf("started in %q", s.Checkout)
	}
	for _, r := range []string{"api", "web"} {
		if !f.RunningIn(filepath.Join(s.Checkout, r)) {
			t.Errorf("not running in its worktree of %s", r)
		}
	}
	want := []string{filepath.Join(s.Checkout, "api"), filepath.Join(s.Checkout, "web")}
	if !slices.Equal(s.Worktrees, want) {
		t.Errorf("worktrees %v, want %v", s.Worktrees, want)
	}
	if plain.Worktrees != nil {
		t.Errorf("a session in the project folder names worktrees %v", plain.Worktrees)
	}
	for _, p := range []proto.SessionStartParams{
		{Repos: []string{"api", "web"}},
		{NewBranch: "other", Repos: []string{"api", "web"}, CheckoutParams: proto.CheckoutParams{Repo: "api"}},
	} {
		if _, err := f.Start(context.Background(), p); apitest.CodeOf(err) != proto.CodeInvalid {
			t.Errorf("%+v: %v", p, err)
		}
	}
	f.Stop()
	again, _ := f.reopen(t)
	if got := sessionOf(t, again, s.ID).Worktrees; !slices.Equal(got, want) {
		t.Errorf("after a restart, worktrees %v, want %v", got, want)
	}
}

// The installer's folder never stands in for a claude on the PATH, and a
// claude in the folder the host runs in, or on a relative PATH entry, is
// never run: a repository could hold one.
func TestClaudeOnThePathWinsAndNoneIsTakenFromTheCurrentFolder(t *testing.T) {
	file := "claude"
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	plant := func(dir string) string {
		t.Helper()
		p := filepath.Join(dir, file)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	plant(filepath.Join(home, ".local", "bin"))
	onPath := plant(t.TempDir())
	t.Setenv("PATH", filepath.Dir(onPath))
	if got, err := findProgram(""); err != nil || got != onPath {
		t.Errorf("with claude on the PATH: %q, %v; want %q", got, err, onPath)
	}

	if err := os.RemoveAll(filepath.Join(home, ".local")); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	plant(repo)
	t.Chdir(repo)
	t.Setenv("PATH", ".")
	if got, err := findProgram(""); err == nil {
		t.Errorf("ran %q from the current folder", got)
	}
}

// A Claude Code too old to run is refused with the way past it, as the
// doctor gives it, not only the versions.
func TestATooOldClaudeIsRefusedWithTheFix(t *testing.T) {
	f := newFixture(t)
	f.version.exe = ""
	f.version.read = func(context.Context, string) (string, error) { return "2.1.100 (Claude Code)", nil }

	_, err := f.Start(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}})

	if err == nil || !strings.Contains(err.Error(), "2.1.100 is too old") || !strings.Contains(err.Error(), "Run claude update") {
		t.Fatalf("err = %v, want the versions and claude update", err)
	}
}

// The status names the version Flockdeck needs when the installed one is
// older, so the first screen can say so before a session is refused.
func TestTheStatusSaysWhenClaudeIsTooOld(t *testing.T) {
	for _, tc := range []struct{ version, needs string }{
		{"2.1.100", MinVersion},
		{MinVersion, ""},
		{"2.2.0", ""},
		{"", ""},
	} {
		var st proto.ClaudeStatus
		st.Version = tc.version
		markTooOld(&st)
		if st.Needs != tc.needs {
			t.Errorf("version %q: needs %q, want %q", tc.version, st.Needs, tc.needs)
		}
	}
}

// Installed with npm, or with Homebrew on a Mac, after the host started,
// claude is in a folder the host's PATH does not have: it is looked for
// there at each check, so it is found with no restart.
func TestClaudeIsFoundWhereNpmAndHomebrewPutIt(t *testing.T) {
	home, appData, prefix, brew := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", appData)
	t.Setenv("PATH", t.TempDir())
	was, wasBrew := npmPrefix, brewDirs
	t.Cleanup(func() { npmPrefix, brewDirs = was, wasBrew })
	npmPrefix = func() string { return prefix }
	brewDirs = []string{brew}

	local := filepath.Join(home, ".local", "bin")
	for _, c := range []struct {
		goos string
		want []string
	}{
		{"windows", []string{local, filepath.Join(appData, "npm"), prefix}},
		{"linux", []string{local, filepath.Join(prefix, "bin")}},
		{"darwin", []string{local, filepath.Join(prefix, "bin"), brew}},
	} {
		if got := installDirs(c.goos); !slices.Equal(got, c.want) {
			t.Errorf("%s: looked in %q, want %q", c.goos, got, c.want)
		}
	}

	if _, err := findProgram(""); err == nil {
		t.Fatal("found a claude with none installed")
	}
	// npm's global folder: claude.cmd on Windows, claude in the prefix's bin elsewhere.
	dir, file := filepath.Join(prefix, "bin"), "claude"
	if runtime.GOOS == "windows" {
		dir, file = filepath.Join(appData, "npm"), "claude.cmd"
	}
	want := filepath.Join(dir, file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := findProgram(""); err != nil || !strings.EqualFold(got, want) {
		t.Errorf("findProgram = %q, %v; want %q", got, err, want)
	}
}

// The settings of a session the host started and stopped before saving go
// when it starts again; a saved session's stay.
func TestSettingsLeftByASessionNeverSavedGo(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	f.written()
	left := []string{f.settingsPath("left"), f.mcpPath("left")}
	for _, p := range left {
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := New(f.o); err != nil {
		t.Fatal(err)
	}
	for _, p := range left {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was kept", filepath.Base(p))
		}
	}
	if _, err := os.Stat(f.settingsPath(s.ID)); err != nil {
		t.Errorf("the saved session's settings: %v", err)
	}
}
