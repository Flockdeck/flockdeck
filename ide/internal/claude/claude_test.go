package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

var git = gittest.Run

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

type fakeTerm struct {
	id   string
	done chan struct{}
	code int
	spec term.Spec
}

func (f *fakeTerm) ID() string            { return f.id }
func (f *fakeTerm) PID() int              { return os.Getpid() }
func (f *fakeTerm) Done() <-chan struct{} { return f.done }
func (f *fakeTerm) ExitCode() int         { return f.code }
func (f *fakeTerm) Close() error {
	select {
	case <-f.done:
	default:
		close(f.done)
	}
	return nil
}

type fakeTerms struct {
	started []*fakeTerm
	fail    error
}

func (f *fakeTerms) Start(s term.Spec) (Terminal, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	t := &fakeTerm{id: id.New(4), done: make(chan struct{}), spec: s}
	f.started = append(f.started, t)
	return t, nil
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
}

// newFixture has a manager whose claude is a file that is never run: the
// terminals are fake, and its version is cached.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{terms: &fakeTerms{}, root: t.TempDir(), claude: t.TempDir()}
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
	uploads := f.projectAttachments("p")
	if fi, err := os.Stat(uploads); err != nil || !fi.IsDir() {
		t.Fatalf("the uploads folder given to claude is not there: %v", err)
	}
	want := []string{"--add-dir", uploads, "--session-id", s.ID, "--settings", f.settingsPath(s.ID), "--model", "opus", "--permission-mode", "plan", "--", "-n is a flag"}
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

func TestResumeAndEarlier(t *testing.T) {
	f := newFixture(t)
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for id, body := range map[string]string{
		"aaaa":  `{"type":"user","message":{"content":"<command-name>x</command-name>"}}` + "\n" + `{"type":"user","message":{"content":"Add a retry button"}}`,
		"empty": `{"type":"mode"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list, err := f.Earlier("p")
	if err != nil || len(list.Conversations) != 1 || list.Conversations[0].Title != "Add a retry button" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "none"}); err == nil {
		t.Error("resumed what is not stored")
	}
	s, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "aaaa" || s.Name != "Add a retry button" || !slices.Equal(f.terms.started[0].spec.Argv[3:5], []string{"--resume", "aaaa"}) {
		t.Errorf("%+v %v", s, f.terms.started[0].spec.Argv)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"}); err != nil || len(f.terms.started) != 1 {
		t.Errorf("resuming a running session started another: %v", err)
	}
	if list, _ := f.Earlier("p"); len(list.Conversations) != 0 {
		t.Errorf("an open conversation is listed as earlier: %+v", list)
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

func TestBadImagesAreRefused(t *testing.T) {
	f := newFixture(t)
	for _, p := range []proto.AttachImageParams{
		{ProjectID: "p", Name: "a.exe", Size: 1}, {ProjectID: "p", Name: "a.png", Size: proto.MaxImageSize + 1},
		{ProjectID: "p", Name: "a.png"}, {ProjectID: "../p", Name: "a.png", Size: 1}, {Name: "a.png", Size: 1},
	} {
		if _, err := f.imagePath(p); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	png := "\x89PNG\r\n\x1a\n0000"
	path, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", Name: "../../shot.PNG", Size: int64(len(png))})
	if err != nil {
		t.Fatal(err)
	}
	if err := saveImage(strings.NewReader("not an image"), path, 12); err == nil {
		t.Error("saved text as an image")
	}
	if err := saveImage(strings.NewReader(png), path, int64(len(png))); err != nil {
		t.Fatal(err)
	}
	if !f.isAttachment("p", path) || f.isAttachment("p", f.root) || f.isAttachment("other", path) {
		t.Error("attachment check")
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
	kids := map[int][]int{1: {2, 3}}
	read := func(pid int) (procMetric, bool) {
		return procMetric{started: map[int]uint64{1: 10, 2: 11, 3: 5}[pid]}, true
	}
	if got := tree(1, kids, read); len(got) != 2 {
		t.Errorf("an older child was counted: %v", got)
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

// Uploads are held whole in memory, so one connection may not open them
// without end.
func TestImageUploadsCountAgainstTheConnection(t *testing.T) {
	f := newFixture(t)
	srv := api.New(api.Options{})
	Register(srv, f.Manager)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	refused := false
	for range 32 {
		e := c.Call("sessions.attachImage", proto.AttachImageParams{ProjectID: "p", Name: "a.png", Size: proto.MaxImageSize}, nil)
		if e != nil {
			if e.Code != proto.CodeUnavailable {
				t.Fatalf("refused with %+v", e)
			}
			refused = true
			break
		}
	}
	if !refused {
		t.Fatal("32 uploads of the largest image were all let through")
	}
}

// After /clear a session holds a new conversation under its old id. The one it
// cleared is listed as earlier and must still open.
func TestTheConversationBeforeAClearCanBeResumed(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"user","message":{"content":"Fix the build"}}`
	if err := os.WriteFile(filepath.Join(dir, s.ID+".jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	after := newID()
	f.Apply(s.ID, f.get(t, s.ID).LaunchID, Event{Name: "SessionStart", Source: "clear", SessionID: after})
	list, err := f.Earlier("p")
	if err != nil || len(list.Conversations) != 1 || list.Conversations[0].ConversationID != s.ID {
		t.Fatalf("earlier %+v %v", list, err)
	}
	r, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: s.ID})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID == s.ID || r.ConversationID != s.ID {
		t.Fatalf("resumed as %+v", r)
	}
	argv := f.terms.started[1].spec.Argv
	if i := slices.Index(argv, "--resume"); i < 0 || argv[i+1] != s.ID {
		t.Fatalf("argv %v", argv)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: s.ID}); err != nil || len(f.terms.started) != 2 {
		t.Fatalf("a second resume started another: %v", err)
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

func writeImage(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\n0000"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Each project's sessions may read its own uploads, after a restart too, and
// the folders made before there was one per project still work.
func TestUploadsArePerProject(t *testing.T) {
	f := newFixture(t)
	mine, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", Name: "a.png", Size: 12})
	if err != nil {
		t.Fatal(err)
	}
	writeImage(t, mine)
	theirs := filepath.Join(f.projectAttachments("q"), "0123456789abcdef", "image-b.png")
	writeImage(t, theirs)
	before := filepath.Join(f.attachments(), "fedcba9876543210", "image-c.png")
	writeImage(t, before)

	start := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}}
	start.Images = []string{theirs}
	if _, err := f.Start(context.Background(), start); err == nil {
		t.Fatal("started with another project's upload")
	}
	start.Images = []string{mine, before}
	s, err := f.Start(context.Background(), start)
	if err != nil {
		t.Fatal(err)
	}
	dirs := func(argv []string) []string {
		var out []string
		for i, a := range argv {
			if a == "--add-dir" {
				out = append(out, argv[i+1])
			}
		}
		return out
	}
	if got := dirs(f.terms.started[0].spec.Argv); !slices.Equal(got, []string{f.projectAttachments("p"), filepath.Dir(before)}) {
		t.Fatalf("added %v", got)
	}
	if _, err := f.Restart(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if got := dirs(f.terms.started[len(f.terms.started)-1].spec.Argv); !slices.Equal(got, []string{f.projectAttachments("p")}) {
		t.Fatalf("after a restart added %v", got)
	}
}

// Uploads are deleted a month after they were made, whichever layout they are
// in, when the host starts.
func TestOldUploadsAreSweptAtStart(t *testing.T) {
	f := newFixture(t)
	month := time.Now().Add(-31 * 24 * time.Hour)
	paths := map[string]bool{ // path: kept
		filepath.Join(f.projectAttachments("p"), "0000000000000001", "image-old.png"): false,
		filepath.Join(f.projectAttachments("p"), "0000000000000002", "image-new.png"): true,
		filepath.Join(f.attachments(), "0000000000000003", "image-old.png"):           false,
		filepath.Join(f.attachments(), "0000000000000004", "image-new.png"):           true,
	}
	for path, kept := range paths {
		writeImage(t, path)
		if !kept {
			for _, p := range []string{path, filepath.Dir(path)} {
				if err := os.Chtimes(p, month, month); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if _, err := New(f.o); err != nil {
		t.Fatal(err)
	}
	for path, kept := range paths {
		_, err := os.Stat(filepath.Dir(path))
		if kept != (err == nil) {
			t.Errorf("%s: kept %v, want %v", path, err == nil, kept)
		}
	}
	if _, err := os.Stat(f.projectAttachments("p")); err != nil {
		t.Errorf("the project's folder went: %v", err)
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

// A fork is a new session on a copy of the conversation, which may be open
// in another session; the copy takes the new session's id.
func TestAForkIsANewSessionOnACopy(t *testing.T) {
	f := newFixture(t)
	f.version.version = "2.1.341 (Claude Code)"
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aaaa.jsonl"), []byte(`{"type":"user","message":{"content":"Add a retry button"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	open, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	fork, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	if fork.ID == open.ID || fork.ConversationID != fork.ID || fork.Name != "Fork of Add a retry button" || len(f.List()) != 2 {
		t.Fatalf("%+v", fork)
	}
	argv := f.terms.started[1].spec.Argv
	want := []string{"--resume", "aaaa", "--fork-session", "--session-id", fork.ID}
	if i := slices.Index(argv, "--resume"); i < 0 || !slices.Equal(argv[i:i+5], want) {
		t.Errorf("forked with %v", argv)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "none", Fork: true}); err == nil {
		t.Error("forked what is not stored")
	}
}

// Without --model a resumed conversation ran on Claude's default, not the
// model the project's sessions start with; a fork ran so too, even of a
// session open on another model.
func TestAResumedOrForkedConversationRunsOnTheProjectsModel(t *testing.T) {
	f := newFixture(t)
	f.version.version = "2.1.341 (Claude Code)"
	f.o.Projects = modelProject{oneProject{f.root}, "haiku"}
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"aaaa", "bbbb"} {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(`{"type":"user","message":{"content":"Add a retry button"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	flag := func(argv []string, name string) string {
		if i := slices.Index(argv, name); i >= 0 && i+1 < len(argv) {
			return argv[i+1]
		}
		return ""
	}
	open, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	if got := flag(f.terms.started[0].spec.Argv, "--model"); got != "haiku" || open.Model != "haiku" {
		t.Fatalf("resumed on %q, session says %q", got, open.Model)
	}
	f.mu.Lock()
	for _, s := range f.sessions {
		if s.ID == open.ID {
			s.Model, s.Effort = "sonnet", "high"
		}
	}
	f.mu.Unlock()
	fork, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	argv := f.terms.started[1].spec.Argv
	if flag(argv, "--model") != "sonnet" || flag(argv, "--effort") != "high" || fork.Model != "sonnet" || fork.Effort != "high" {
		t.Fatalf("a fork of an open session ran with %v as %+v", argv, fork)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "bbbb", Fork: true}); err != nil {
		t.Fatal(err)
	}
	if got := flag(f.terms.started[2].spec.Argv, "--model"); got != "haiku" {
		t.Fatalf("a fork of a closed conversation ran on %q", got)
	}
}

// A fork restarted before its copy was stored started an empty conversation,
// and the context it was a fork of was gone.
func TestAForkRestartedBeforeItsCopyIsStoredIsForkedAgain(t *testing.T) {
	f := newFixture(t)
	f.version.version = "2.1.341 (Claude Code)"
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(id string) {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(`{"type":"user","message":{"content":"Add a retry button"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("aaaa")
	fork, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	if fork.ForkOf != "aaaa" {
		t.Fatalf("the fork does not say what it is of: %+v", fork)
	}
	tail := func(n int) []string {
		argv := f.terms.started[n].spec.Argv
		i := slices.Index(argv, "--resume")
		if i < 0 {
			return nil
		}
		return argv[i:min(len(argv), i+5)]
	}
	if _, err := f.Restart(context.Background(), fork.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := tail(1), []string{"--resume", "aaaa", "--fork-session", "--session-id", fork.ID}; !slices.Equal(got, want) {
		t.Fatalf("restarted with %v, want %v", got, want)
	}
	write(fork.ID)
	if _, err := f.Restart(context.Background(), fork.ID); err != nil {
		t.Fatal(err)
	}
	if got := tail(2); len(got) < 2 || got[1] != fork.ID || slices.Contains(got, "--fork-session") {
		t.Fatalf("a stored copy was not resumed: %v", f.terms.started[2].spec.Argv)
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

// A fork of a session in plan mode ran in the user's default mode.
func TestAForkRunsInTheModeItsSessionIsIn(t *testing.T) {
	f := newFixture(t)
	f.version.version = "2.1.341 (Claude Code)"
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aaaa.jsonl"), []byte(`{"type":"user","message":{"content":"Plan it"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mode := func(n int) string {
		argv := f.terms.started[n].spec.Argv
		if i := slices.Index(argv, "--permission-mode"); i >= 0 && i+1 < len(argv) {
			return argv[i+1]
		}
		return ""
	}
	// A closed conversation from Earlier keeps the project's default.
	_, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := mode(0); got != "" {
		t.Fatalf("a fork of a closed conversation ran in %q", got)
	}
	open, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	e, err := parse([]byte(`{"hook_event_name":"UserPromptSubmit","permission_mode":"plan"}`))
	if err != nil {
		t.Fatal(err)
	}
	f.Apply(open.ID, f.get(t, open.ID).LaunchID, e)
	fork, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := mode(2); got != "plan" {
		t.Fatalf("the fork ran in %q, not plan: %v", got, f.terms.started[2].spec.Argv)
	}
	if _, err := f.Restart(context.Background(), fork.ID); err != nil {
		t.Fatal(err)
	}
	if got := mode(3); got != "plan" {
		t.Fatalf("the restarted fork ran in %q", got)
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
