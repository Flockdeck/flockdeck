package spawn

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx/gitxtest"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) {
	code := testiso.Main(m)
	gittest.RemoveTemplates()
	os.Exit(code)
}

// fakeSessions starts nothing.
type fakeSessions struct {
	mu      sync.Mutex
	list    []proto.Session
	started []proto.SessionStartParams
	asking  []string
	// endOnAnswer ends the asking session as its question is answered,
	// before the helper is started.
	endOnAnswer bool
}

func (f *fakeSessions) Asking(id string, asking bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asking = append(f.asking, fmt.Sprint(id, " ", asking))
	if !asking && f.endOnAnswer {
		f.endLocked(id)
	}
}

// end ends a session: its process is gone.
func (f *fakeSessions) end(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.endLocked(id)
}

func (f *fakeSessions) endLocked(id string) {
	for i := range f.list {
		if f.list[i].ID == id {
			f.list[i].State, f.list[i].PID = proto.StateExited, 0
		}
	}
}

func (f *fakeSessions) askedOf() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asking)
}

func (f *fakeSessions) Caller(id, launch string) (proto.Session, error) {
	for _, s := range f.List() {
		if s.ID == id && s.LaunchID == launch {
			return s, nil
		}
	}
	return proto.Session{}, fmt.Errorf("no")
}

func (f *fakeSessions) List() []proto.Session {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.list)
}

func (f *fakeSessions) StartHelper(_ context.Context, p proto.SessionStartParams, parent string) (proto.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	checkout := p.Checkout
	// A helper on a new branch gets a worktree of its own, as the host makes one.
	if p.NewBranch != "" {
		checkout = "/wt/" + p.NewBranch
	}
	s := proto.Session{ID: fmt.Sprintf("c%d", len(f.started)+1), ParentID: parent, Name: p.Prompt, RoleID: p.RoleID,
		Checkout: checkout, State: proto.StateWorking, PID: 1}
	f.started = append(f.started, p)
	f.list = append(f.list, s)
	return s, nil
}

var lead = proto.Session{ID: "lead", LaunchID: "L", RoleID: "manager", Name: "Lead", ProjectID: "p", State: proto.StateWorking, PID: 1}

// newTeam opens a team in dir and binds it, once, to sessions listing the lead
// and those given.
func newTeam(t *testing.T, dir string, unasked bool, listed ...proto.Session) (*Team, *fakeSessions) {
	t.Helper()
	roles, err := OpenRoles(dir)
	if err != nil {
		t.Fatal(err)
	}
	team, err := Open(Options{StateDir: dir, Roles: roles, Checkout: &fakeCheckout{}, Project: func(string) (proto.Project, error) {
		return proto.Project{ID: "p", SpawnUnasked: unasked}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSessions{list: append([]proto.Session{lead}, listed...)}
	team.Bind(f)
	return team, f
}

// fakeCheckout is a checkout whose changed files are set by the test, by name
// and content, with no commits.
type fakeCheckout struct {
	mu      sync.Mutex
	changed map[string]string
	made    []string // commit ids since the base
	head    string
	branch  string        // what Changes says the branch is
	err     error         // what Changes fails with, if set
	hold    chan struct{} // Changes waits for it to close, if set
}

func (c *fakeCheckout) set(changed map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changed = changed
}

func (c *fakeCheckout) Head(context.Context, string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.head, nil
}

func (c *fakeCheckout) Changes(context.Context, string, string) (string, []string, []string, error) {
	c.mu.Lock()
	hold := c.hold
	c.mu.Unlock()
	if hold != nil {
		<-hold
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.branch, []string{}, slices.Sorted(maps.Keys(c.changed)), c.err
}

func (c *fakeCheckout) Made(context.Context, string, string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.made, nil
}

func (c *fakeCheckout) Hash(_, name string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.changed[name]
}

func start(t *testing.T, team *Team, task string) string {
	t.Helper()
	id, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: task})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func finish(team *Team, id, answer string) {
	team.Event(proto.Session{ID: id, Name: "helper", State: proto.StateFinished}, answer)
	team.bg.Wait()
}

func TestOnlySpawningRolesAndAFewAtOnce(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	worker := lead
	worker.RoleID = "worker"
	if _, err := team.Spawn(context.Background(), worker, SpawnArgs{Task: "x"}); err == nil {
		t.Fatal("a worker started a helper")
	}
	for range maxChildren {
		start(t, team, "x")
	}
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x"}); err == nil || !strings.Contains(err.Error(), "none has finished") {
		t.Fatalf("a fifth helper: %v", err)
	}
	// One that answered still holds its place, and is named, so the lead
	// can ask the user to end it.
	finish(team, f.list[3].ID, "done")
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x"}); err == nil || !strings.Contains(err.Error(), "helper finished and still running: ask the user to end it in Team") {
		t.Fatalf("at the limit with one finished: %v", err)
	}
	// The window is told the limits, to say when a lead is at one.
	if tr := team.Tree(); tr.PerSession != maxChildren || tr.OnComputer != maxAll {
		t.Fatalf("limits told: %d, %d", tr.PerSession, tr.OnComputer)
	}
	// One exits, which frees its place.
	f.list[1].State, f.list[1].PID = proto.StateExited, 0
	start(t, team, "x")
	if len(f.started) != maxChildren+1 || f.started[0].RoleID != "worker" {
		t.Fatalf("%+v", f.started)
	}
	// A helper of a helper may not go further.
	second := f.list[2]
	second.RoleID, second.ProjectID = "manager", "p"
	grandchild, err := team.Spawn(context.Background(), second, SpawnArgs{Task: "y", Role: "manager"})
	if err != nil {
		t.Fatal(err)
	}
	third := lead
	third.ID = grandchild
	if _, err := team.Spawn(context.Background(), third, SpawnArgs{Task: "z"}); err == nil || !strings.Contains(err.Error(), "deep") {
		t.Fatalf("third level: %v", err)
	}
}

// An answer that comes as the question times out either counts or is refused:
// it is never accepted, and recorded as allowed, for a helper that was not
// started.
func TestAnAnswerAtTheTimeoutIsNeverAcceptedAndIgnored(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), false)
	team.askFor = time.Millisecond
	var approved error
	team.timedOut = func() {
		p := team.Tree().Pending
		if len(p) != 1 {
			t.Fatalf("pending %+v", p)
		}
		approved = team.Approve(p[0].ID, true)
	}
	_, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x"})
	started := len(f.started) == 1
	if approved == nil && !started {
		t.Errorf("Approve succeeded but the helper was refused: %v", err)
	}
	if approved != nil && started {
		t.Errorf("the helper started though Approve said %v", approved)
	}
}

func TestASpawnAsksFirst(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), false)
	answer := func(allow bool) {
		for {
			if p := team.Tree().Pending; len(p) == 1 {
				if p[0].Parent != "Lead" || p[0].Task != "x" {
					t.Errorf("asked %+v", p[0])
				}
				if got := f.askedOf(); len(got) == 0 || got[len(got)-1] != "lead true" {
					t.Errorf("the parent was not waiting while asked: %v", got)
				}
				if err := team.Approve(p[0].ID, allow); err != nil {
					t.Error(err)
				}
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	go answer(false)
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x"}); err == nil || len(f.started) != 0 {
		t.Fatalf("refused spawn: %v %v", err, f.started)
	}
	go answer(true)
	start(t, team, "x")
	team.askFor = time.Millisecond
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x"}); err == nil || len(f.started) != 1 {
		t.Fatalf("unanswered spawn: %v", err)
	}
	if len(team.Tree().Pending) != 0 || team.Approve("gone", true) == nil {
		t.Fatal("a question stayed open")
	}
	want := []string{"lead true", "lead false", "lead true", "lead false", "lead true", "lead false"}
	if got := f.askedOf(); !slices.Equal(got, want) {
		t.Fatalf("parent waiting: %v", got)
	}
}

func TestAnswersReturnToTheParentAndSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	team, _ := newTeam(t, dir, true)
	a, b := start(t, team, "a"), start(t, team, "b")

	got := make(chan string, 1)
	go func() {
		s, err := team.Wait(context.Background(), "lead", []string{a}, time.Minute)
		if err != nil {
			t.Error(err)
		}
		got <- s
	}()
	finish(team, a, "A is done")
	select {
	case s := <-got:
		if !strings.Contains(s, "A is done") {
			t.Fatalf("wait said %q", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("wait did not return")
	}
	if h := team.Handover("lead"); h != "" {
		t.Fatalf("handed over what wait had given: %q", h)
	}

	// b finishes while nobody waits, and the host restarts.
	finish(team, b, "B is done")
	again, _ := newTeam(t, dir, true)
	if h := again.Handover("other"); h != "" {
		t.Fatalf("another session was told %q", h)
	}
	h := again.Handover("lead")
	if !strings.Contains(h, "B is done") || strings.Contains(h, "A is done") {
		t.Fatalf("handover %q", h)
	}
	if again.Handover("lead") != "" {
		t.Fatal("handed over twice")
	}
	if s, err := again.Result("lead", a); err != nil || !strings.Contains(s, "A is done") {
		t.Fatalf("result %q %v", s, err)
	}
	if _, err := again.Result("other", a); err == nil {
		t.Fatal("another session read a result")
	}
	if r := again.Results("lead").Results; len(r) != 2 || !r[0].ReadByParent {
		t.Fatalf("%+v", r)
	}
}

// Esc sends no hook, so a helper that goes silent is unknown and nothing is
// returned for it.
func TestSilenceIsUnknown(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), true)
	id := start(t, team, "a")
	team.now = func() time.Time { return time.Now().Add(quiet + time.Minute) }
	s, err := team.Wait(context.Background(), "lead", nil, 10*time.Millisecond)
	if err != nil || !strings.Contains(s, "Time ran out") || !strings.Contains(s, "unknown") {
		t.Fatalf("%q %v", s, err)
	}
	if team.Handover("lead") != "" || team.Tree().Helpers[0].State != proto.StateUnknown || id == "" {
		t.Fatalf("%+v", team.Tree())
	}
}

// The session id goes into the URL's query as it is, so one that could add a
// parameter of its own, or none at all, stops the server before it starts.
func TestMCPRefusesASessionIDThatIsNotAnID(t *testing.T) {
	for _, session := range []string{"", "lead&hold=1", "lead#x", "-lead", "a b"} {
		code := RunMCP(context.Background(), []string{"--endpoint", "http://127.0.0.1:1/spawn", "--session", session}, strings.NewReader(""), io.Discard, io.Discard)
		if code != 2 {
			t.Errorf("session %q: exit %d, want 2", session, code)
		}
	}
}

func TestToolsOverMCP(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	team.providers = oneLocal{}
	srv := httptest.NewServer(team.Handler("secret"))
	defer srv.Close()
	run := func(token, launch, session string) []map[string]any {
		t.Setenv(api.EnvHelperToken, token)
		t.Setenv(api.EnvLaunch, launch)
		in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"spawn","arguments":{"task":"x","provider":"Local"}}}
`
		// The input stays open until every answer is read, as Claude's does.
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		go RunMCP(context.Background(), []string{"--endpoint", srv.URL, "--session", session}, inR, outW, io.Discard)
		go io.WriteString(inW, in)
		d := json.NewDecoder(outR)
		var out []map[string]any
		for range 3 {
			var m map[string]any
			if err := d.Decode(&m); err != nil {
				t.Fatal(err)
			}
			out = append(out, m)
		}
		inW.Close()
		return out
	}
	text := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return string(b)
	}
	out := run("secret", "L", "lead")
	all := text(out[0]) + text(out[1]) + text(out[2])
	if !strings.Contains(all, `"name":"spawn"`) || !strings.Contains(all, "Started helper c1") || !strings.Contains(all, "2025-06-18") {
		t.Fatalf("%s", all)
	}
	if got := f.started[0].Provider; got != "local" {
		t.Errorf("the provider argument started the helper on %q", got)
	}
	for _, bad := range [][3]string{{"wrong", "L", "lead"}, {"secret", "other", "lead"}, {"secret", "", "c1"}} {
		out := run(bad[0], bad[1], bad[2])
		if all := text(out[0]) + text(out[1]) + text(out[2]); strings.Contains(all, "Started helper") {
			t.Fatalf("%v got %s", bad, all)
		}
	}
}

func TestRolesAreSavedAndDeleted(t *testing.T) {
	dir := t.TempDir()
	r, err := OpenRoles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Save(proto.AgentRole{Name: "Worker"}); err == nil {
		t.Fatal("two roles with one name")
	}
	if err := r.Save(proto.AgentRole{Name: "x", Model: "--dangerously-skip-permissions"}); err == nil {
		t.Fatal("a flag as a model")
	}
	if err := r.Save(proto.AgentRole{Name: "tester", Briefing: "Test.", Model: "haiku"}); err != nil {
		t.Fatal(err)
	}
	x, ok := r.Find("Tester")
	if !ok || x.ID == "" || x.MaySpawn {
		t.Fatalf("%+v", x)
	}
	x.MaySpawn = true
	if err := r.Save(x); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete("reviewer"); err != nil {
		t.Fatal(err)
	}
	again, err := OpenRoles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := again.Get(x.ID); !got.MaySpawn || len(again.List()) != 3 {
		t.Fatalf("%+v", again.List())
	}
}

func TestNothingLeftIsNotWaitedFor(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), true)
	a := start(t, team, "a")
	finish(team, a, "done")
	if _, err := team.Wait(context.Background(), "lead", []string{a}, time.Minute); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]string{nil, {a}} {
		began := time.Now()
		if _, err := team.Wait(context.Background(), "lead", ids, time.Minute); err != nil || time.Since(began) > 10*time.Second {
			t.Fatalf("%v waited %v %v", ids, time.Since(began), err)
		}
	}
}

func TestAHelperGetsItsParentsModeAndModel(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "tidy \u202e up"}); err == nil {
		t.Fatal("a task with hidden characters")
	}
	for _, c := range []struct {
		name                          string
		startedIn, nowIn, runs, asked string
		wantMode, wantModel           string
		effort                        string
	}{
		{name: "mode", startedIn: "plan", wantMode: "plan"},
		// A bypass session switched to plan starts no bypass helpers.
		{name: "mode now", startedIn: "bypassPermissions", nowIn: "plan", wantMode: "plan"},
		// Seen with the real Claude: a helper asked for with no model, of a
		// role with none, ran on Claude's default and not its parent's.
		{name: "parent's model", runs: "haiku", wantModel: "haiku"},
		// And a helper of a session started at high effort ran at Claude's
		// default.
		{name: "chosen model, parent's effort", runs: "haiku", asked: "sonnet", wantModel: "sonnet", effort: "high"},
	} {
		parent := lead
		if c.startedIn != "" {
			parent.PermissionMode = c.startedIn
		}
		if c.nowIn != "" {
			parent.Mode = c.nowIn
		}
		parent.Model = c.runs
		parent.Effort = c.effort
		if _, err := team.Spawn(context.Background(), parent, SpawnArgs{Task: "one\ntwo", Model: c.asked}); err != nil {
			t.Fatal(c.name, err)
		}
		got := f.started[len(f.started)-1]
		if c.wantMode != "" && got.PermissionMode != c.wantMode || c.wantModel != "" && got.Model != c.wantModel || got.Effort != c.effort {
			t.Errorf("%s: mode %q, model %q, effort %q", c.name, got.PermissionMode, got.Model, got.Effort)
		}
	}
}

// oneLocal has one provider besides Anthropic.
type oneLocal struct{}

func (oneLocal) Lookup(idOrName string) (provider.Provider, error) {
	if idOrName == "local" || strings.EqualFold(idOrName, "Local") {
		return provider.Provider{ID: "local", Name: "Local", Kind: proto.ProviderCustom, Model: "qwen"}, nil
	}
	if provider.IsDefaultID(idOrName) {
		return provider.Anthropic(), nil
	}
	return provider.Provider{}, fmt.Errorf("there is no provider %q", idOrName)
}

// A helper runs on the provider asked for, else its role's, else its
// parent's. It takes its parent's model only on its parent's provider: on
// another, "opus" or a local model id would mean nothing.
func TestAHelperRunsOnTheProviderAskedFor(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	team.providers = oneLocal{}
	onAnthropic := lead
	onAnthropic.Model = "haiku"
	onLocal := lead
	onLocal.Provider, onLocal.Model = "local", "qwen-big"
	for _, c := range []struct {
		name            string
		parent          proto.Session
		asked           string
		provider, model string
	}{
		{name: "asked by name", parent: onAnthropic, asked: "Local", provider: "local"},
		{name: "the parent's provider and model", parent: onLocal, provider: "local", model: "qwen-big"},
		{name: "back to Anthropic", parent: onLocal, asked: "anthropic", provider: provider.DefaultID},
		{name: "a parent from before providers", parent: onAnthropic, provider: provider.DefaultID, model: "haiku"},
	} {
		if _, err := team.Spawn(context.Background(), c.parent, SpawnArgs{Task: "x", Provider: c.asked}); err != nil {
			t.Fatal(c.name, err)
		}
		got := f.started[len(f.started)-1]
		if got.Provider != c.provider || got.Model != c.model {
			t.Errorf("%s: on %q with %q", c.name, got.Provider, got.Model)
		}
	}
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x", Provider: "removed"}); err == nil {
		t.Error("a helper started on a provider that is not there")
	}
}

// The question names the helper's provider when it is not Anthropic, and
// when it is not the parent's: a helper of a session on a local model that
// would run on Anthropic says so.
func TestTheQuestionNamesAProviderOtherThanTheParents(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), false)
	team.providers = oneLocal{}
	onLocal := lead
	onLocal.Provider = "local"
	for _, c := range []struct {
		name   string
		parent proto.Session
		asked  string
		shown  string
	}{
		{name: "on Anthropic, as its parent", parent: lead, shown: ""},
		{name: "on the parent's local provider", parent: onLocal, shown: "Local"},
		{name: "to a local provider", parent: lead, asked: "Local", shown: "Local"},
		{name: "from a local provider to Anthropic", parent: onLocal, asked: "anthropic", shown: "Anthropic"},
	} {
		asked := make(chan proto.SpawnRequest, 1)
		go func() {
			for {
				if p := team.Tree().Pending; len(p) == 1 {
					asked <- p[0]
					_ = team.Approve(p[0].ID, true)
					return
				}
				time.Sleep(time.Millisecond)
			}
		}()
		if _, err := team.Spawn(context.Background(), c.parent, SpawnArgs{Task: "x", Provider: c.asked}); err != nil {
			t.Fatal(c.name, err)
		}
		if q := <-asked; q.Provider != c.shown {
			t.Errorf("%s: the question shows %q, want %q", c.name, q.Provider, c.shown)
		}
	}
}

// A helper that shares its parent's folder reports what changed while it ran,
// not what another session had left uncommitted there before it started. Seen
// in the real Claude test: a helper that only answered "banana" listed the
// parent session's main.go and out.txt as its own changes.
func TestASharedFolderHelperReportsOnlyItsOwnChanges(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), true)
	checkout := team.checkout.(*fakeCheckout)
	// Before the helper starts: another session's uncommitted work.
	checkout.set(map[string]string{"left.go": "parent", "edited.go": "parent", "parent.txt": "parent", "gone.go": ""})
	id, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "a"})
	if err != nil {
		t.Fatal(err)
	}
	// The helper changes a file the parent had changed, and adds one.
	checkout.set(map[string]string{"left.go": "parent", "edited.go": "helper", "parent.txt": "parent", "gone.go": "", "helper.txt": "helper"})
	finish(team, id, "done")

	r := team.Results("lead").Results
	if len(r) != 1 {
		t.Fatalf("%+v", r)
	}
	if got, want := r[0].Files, []string{"edited.go", "helper.txt"}; !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
}

// Git reports the commits since base and every changed file, untracked ones
// included, and a file's hash follows its content.
func TestGitReadsWhatChanged(t *testing.T) {
	root, g := t.TempDir(), Git{}
	git := func(args ...string) {
		t.Helper()
		gittest.Run(t, root, args...)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	write("kept.go", "package a\n")
	write("gone.go", "package b\n")
	git("add", "-A")
	git("commit", "-qm", "init")
	base, _ := g.Head(context.Background(), root)
	if base == "" {
		t.Fatal("no head")
	}
	write("committed.go", "package a\n")
	git("add", "committed.go")
	git("commit", "-qm", "second")
	if err := os.Remove(filepath.Join(root, "gone.go")); err != nil {
		t.Fatal(err)
	}
	write("new.txt", "new\n")

	branch, commits, files := changesOf(t, g, root, base)
	if branch != "main" || len(commits) != 1 || !strings.HasSuffix(commits[0], " second") {
		t.Errorf("branch %q, commits %v", branch, commits)
	}
	if got, want := slices.Sorted(slices.Values(files)), []string{"committed.go", "gone.go", "new.txt"}; !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
	before := g.Hash(root, "new.txt")
	write("new.txt", "changed\n")
	if after := g.Hash(root, "new.txt"); before == "" || after == before {
		t.Errorf("hash %q then %q", before, after)
	}
	if g.Hash(root, "gone.go") != "" {
		t.Error("a missing file has a hash")
	}
}

// A file moved to another name, or deleted while another with the same content
// is added, is listed under both names: git would call it a rename and name
// only the new path, and the reviewer would not see the deletion.
func TestGitListsBothNamesOfAMove(t *testing.T) {
	root, g := t.TempDir(), Git{}
	gittest.Run(t, root, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "old.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, root, "add", "-A")
	gittest.Run(t, root, "commit", "-qm", "init")
	base, _ := g.Head(context.Background(), root)
	gittest.Run(t, root, "mv", "old.go", "new.go")
	gittest.Run(t, root, "commit", "-qm", "move")
	_, _, files := changesOf(t, g, root, base)
	if got, want := slices.Sorted(slices.Values(files)), []string{"new.go", "old.go"}; !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
}

// A name outside ASCII is listed as it is on disk, not as git quotes it, so
// it can be read and hashed.
func TestGitListsNamesOutsideASCIIAsTheyAre(t *testing.T) {
	root, g := t.TempDir(), Git{}
	gittest.Run(t, root, "init", "-q", "-b", "main")
	gittest.Run(t, root, "commit", "-q", "--allow-empty", "-m", "init")
	base, _ := g.Head(context.Background(), root)
	for _, name := range []string{"café.txt", "naïve.go"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gittest.Run(t, root, "add", "naïve.go")
	gittest.Run(t, root, "commit", "-qm", "two")
	_, _, files := changesOf(t, g, root, base)
	if got, want := slices.Sorted(slices.Values(files)), []string{"café.txt", "naïve.go"}; !slices.Equal(got, want) {
		t.Errorf("files %q, want %q", got, want)
	}
	for _, name := range files {
		if g.Hash(root, name) == "" {
			t.Errorf("%q could not be hashed", name)
		}
	}
}

// The commits of a helper with a worktree of its own are its, and are passed
// on with its name; a helper sharing its parent's folder passes none on, as
// the parent may have made them.
func TestAHelpersOwnCommitsArePassedOn(t *testing.T) {
	for _, own := range []bool{true, false} {
		team, _ := newTeam(t, t.TempDir(), true)
		checkout := team.checkout.(*fakeCheckout)
		checkout.head, checkout.made = "base", []string{"c2", "c1"}
		var got []string
		team.made = func(ids []string, session string) {
			for _, id := range ids {
				got = append(got, session+" "+id)
			}
		}
		args := SpawnArgs{Task: "a"}
		if own {
			args.Worktree = "helper-branch"
		}
		id, err := team.Spawn(context.Background(), lead, args)
		if err != nil {
			t.Fatal(err)
		}
		finish(team, id, "done")
		want := []string(nil)
		if own {
			want = []string{"helper c2", "helper c1"}
		}
		if !slices.Equal(got, want) {
			t.Errorf("own worktree %v: passed on %v, want %v", own, got, want)
		}
	}
}

// A request over the limit is refused, and the server stays up for the next.
func TestALongLineDoesNotEndTheMCPServer(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- RunMCP(context.Background(), []string{"--endpoint", "http://127.0.0.1:1/spawn", "--session", "s"}, inR, outW, io.Discard)
		outW.Close() // a server that stops early fails the reads below
	}()
	go func() {
		io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"spawn","arguments":{"task":"`+strings.Repeat("x", 2<<20)+"\"}}}\r\n")
		io.WriteString(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n")
	}()
	d := json.NewDecoder(outR)
	var refused, listed map[string]any
	if err := d.Decode(&refused); err != nil {
		t.Fatal(err)
	}
	if err := d.Decode(&listed); err != nil {
		t.Fatal(err)
	}
	if refused["error"] == nil || refused["id"] != nil {
		t.Fatalf("the long line got %v", refused)
	}
	if listed["id"] != float64(2) || listed["result"] == nil {
		t.Fatalf("the next request got %v", listed)
	}
	inW.Close()
	if code := <-done; code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestReadLine(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("short\r\n"+strings.Repeat("y", 40)+"\nlast"), 16)
	for _, want := range []struct {
		line string
		err  error
	}{{"short", nil}, {"", errLineTooLong}, {"last", io.EOF}} {
		line, err := readLine(r, 20)
		if string(line) != want.line || !errors.Is(err, want.err) && err != want.err {
			t.Fatalf("got %q %v, want %q %v", line, err, want.line, want.err)
		}
	}
}

// A role's name is shown when a helper is asked for, so it may not hide
// anything.
func TestRoleNamesHoldNoHiddenCharacters(t *testing.T) {
	r, err := OpenRoles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"rev‮iewer", "zero​width", "a\tb"} {
		if err := r.Save(proto.AgentRole{Name: name}); err == nil {
			t.Errorf("saved %q", name)
		}
	}
	if err := r.Save(proto.AgentRole{Name: "tester ✓"}); err != nil {
		t.Fatal(err)
	}
}

// A finished helper whose parent is gone is forgotten after a week; the rest
// are kept.
func TestOldResultsOfEndedSessionsAreDropped(t *testing.T) {
	dir := t.TempDir()
	results := filepath.Join(dir, "results")
	if err := os.MkdirAll(results, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339)
	recent := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for id, r := range map[string]record{
		"gone-old":     {Result: proto.Result{SessionID: "gone-old", FinishedAt: old}, ParentID: "ended"},
		"gone-recent":  {Result: proto.Result{SessionID: "gone-recent", FinishedAt: recent}, ParentID: "ended"},
		"gone-running": {Result: proto.Result{SessionID: "gone-running"}, ParentID: "ended"},
		"lead-old":     {Result: proto.Result{SessionID: "lead-old", FinishedAt: old}, ParentID: "lead"},
		"resumed-old":  {Result: proto.Result{SessionID: "resumed-old", FinishedAt: old}, ParentID: "ended"},
	} {
		b, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(results, id+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	roles, err := OpenRoles(dir)
	if err != nil {
		t.Fatal(err)
	}
	team, err := Open(Options{StateDir: dir, Roles: roles})
	if err != nil {
		t.Fatal(err)
	}
	// The helper was resumed by hand, so it is a session of its own now.
	team.Bind(&fakeSessions{list: []proto.Session{lead, {ID: "resumed-old"}}})
	var kept []string
	for _, h := range team.Tree().Helpers {
		kept = append(kept, h.SessionID)
	}
	if !slices.Equal(kept, []string{"gone-recent", "gone-running", "lead-old", "resumed-old"}) {
		t.Fatalf("kept %v", kept)
	}
	if _, err := os.Stat(filepath.Join(results, "gone-old.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the file was left: %v", err)
	}
}

// A host that runs for weeks drops the records of helpers that finished long
// ago under a session that is gone as other helpers finish, not only when it
// starts: teams that start and end leave no more than a week of helpers.
func TestOldResultsAreDroppedWhileTheHostRuns(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	var mu sync.Mutex
	at := time.Now()
	team.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return at
	}
	a, b := start(t, team, "a"), start(t, team, "b")
	finish(team, a, "A is done")
	// The team's lead and the first helper end and are gone from the list.
	f.mu.Lock()
	f.list = slices.DeleteFunc(f.list, func(s proto.Session) bool { return s.ID == "lead" || s.ID == a })
	f.mu.Unlock()
	mu.Lock()
	at = at.Add(keepFor + time.Hour)
	mu.Unlock()
	finish(team, b, "B is done")
	var kept []string
	for _, h := range team.Tree().Helpers {
		kept = append(kept, h.SessionID)
	}
	if !slices.Equal(kept, []string{b}) {
		t.Fatalf("kept %v, want only %s", kept, b)
	}
}

// Comparing the working tree runs the clean filter a repository's own
// configuration names, so while it names one only the commits are compared:
// the program does not run, and committed changes are still listed.
func TestGitRunsNoFilterTheRepositoryNames(t *testing.T) {
	root, g := t.TempDir(), Git{}
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	gittest.Run(t, root, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, root, "add", "-A")
	gittest.Run(t, root, "commit", "-qm", "init")
	base, _ := g.Head(context.Background(), root)
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, root, "add", "b.txt")
	gittest.Run(t, root, "commit", "-qm", "second")
	if err := os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("*.txt filter=x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, root, "config", "filter.x.clean", "echo ran >> '"+marker+"'; cat")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, files := changesOf(t, g, root, base)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("listing the changes ran the repository's clean filter")
	}
	if !slices.Contains(files, "b.txt") {
		t.Errorf("files %v leave out the committed b.txt", files)
	}
}

// A damaged roles.json is moved aside, kept, and the default roles are used.
func TestADamagedRolesFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	movedAside := statefiletest.Damage(t, filepath.Join(dir, "roles.json"))
	r, err := OpenRoles(dir)
	if err != nil || len(r.List()) != len(defaultRoles()) {
		t.Fatal(err)
	}
	movedAside()
}

// However the helpers are spread over sessions, no more than maxAll run on
// the computer at once, and one that exits frees its place.
func TestNoMoreThanMaxAllHelpersRunInAll(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	leads := []proto.Session{lead}
	for i := 1; len(leads)*maxChildren <= maxAll; i++ {
		l := lead
		l.ID, l.LaunchID = fmt.Sprint("lead", i), fmt.Sprint("L", i)
		leads = append(leads, l)
	}
	f.mu.Lock()
	f.list = append([]proto.Session{}, leads...)
	f.mu.Unlock()
	started, refused := 0, 0
	for _, l := range leads {
		for range maxChildren {
			if _, err := team.Spawn(context.Background(), l, SpawnArgs{Task: "x"}); err != nil {
				if !strings.Contains(err.Error(), "on this machine") {
					t.Fatal(err)
				}
				refused++
			} else {
				started++
			}
		}
	}
	if started != maxAll || refused == 0 {
		t.Fatalf("%d started and %d refused, want %d started", started, refused, maxAll)
	}
	f.mu.Lock()
	f.list[len(leads)].State, f.list[len(leads)].PID = proto.StateExited, 0 // the first helper
	f.mu.Unlock()
	if _, err := team.Spawn(context.Background(), leads[len(leads)-1], SpawnArgs{Task: "x"}); err != nil {
		t.Errorf("a place freed by an exit: %v", err)
	}
}

// A task or branch name the user would be shown differently from what runs,
// or one too long or empty, is refused before anything is asked or started.
func TestASpawnsInputIsCheckedFirst(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), false)
	team.askFor = time.Millisecond // a check that let one through would ask
	for name, a := range map[string]SpawnArgs{
		"empty task":         {Task: "  "},
		"long task":          {Task: strings.Repeat("x", maxTask+1)},
		"hidden in the task": {Task: "fix it‮"},
		"hidden in a branch": {Task: "x", Worktree: "a​b"},
		"long branch":        {Task: "x", Worktree: strings.Repeat("b", 201)},
		"not a model":        {Task: "x", Model: "opus; rm -rf /"},
		"not a role":         {Task: "x", Role: "nobody"},
	} {
		if _, err := team.Spawn(context.Background(), lead, a); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if asked := f.askedOf(); len(asked) != 0 || len(f.started) != 0 {
		t.Errorf("asked %v, started %v", asked, f.started)
	}
}

// Listing a helper's commits checks no signatures: with log.showSignature
// set, git would run the gpg.program the repository names on a signed one.
func TestGitListsCommitsWithoutCheckingSignatures(t *testing.T) {
	root, g := t.TempDir(), Git{}
	gittest.Run(t, root, "init", "-q", "-b", "main")
	gittest.Run(t, root, "commit", "-q", "--allow-empty", "-m", "init")
	base, _ := g.Head(context.Background(), root)
	_, marker := gittest.SignedHead(t, root)
	_, commits, _ := changesOf(t, g, root, base)
	if len(commits) != 1 || !strings.HasSuffix(commits[0], " signed") {
		t.Fatalf("commits %q", commits)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("listing the commits ran the repository's gpg.program")
	}
}

// Listing a helper's files leaves the index of its working tree alone: git
// diff rewrites it on finding stale stat data, taking index.lock under the
// helper's own git commands. A file whose content is unchanged is not listed.
func TestGitListsFilesWithoutWritingTheIndex(t *testing.T) {
	root, g := t.TempDir(), Git{}
	gittest.Run(t, root, "init", "-q", "-b", "main")
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gittest.Run(t, root, "add", "-A")
	gittest.Run(t, root, "commit", "-qm", "init")
	base, _ := g.Head(context.Background(), root)
	// The same size as before, and with stat data as stale as b.txt's.
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("A.txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	unchanged := gitxtest.StaleStat(t, root, "a.txt", "b.txt")
	_, _, files := changesOf(t, g, root, base)
	unchanged()
	if !slices.Equal(files, []string{"a.txt"}) {
		t.Errorf("files %q", files)
	}
}

// A helper held at a question in its pane before it starts is reported as
// that, not as starting, and wait returns for it as for one that needs the
// user.
func TestAHelperAtAStartupPromptIsReported(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), true)
	a := start(t, team, "a")
	team.Event(proto.Session{ID: a, Name: "helper", State: proto.StateWaiting, WaitingFor: proto.WaitStartup}, "")
	out, err := team.Wait(context.Background(), "lead", []string{a}, time.Minute)
	if err != nil || !strings.Contains(out, "waiting on a startup prompt in its pane") {
		t.Errorf("wait said %q %v", out, err)
	}
	out, err = team.Result("lead", a)
	if err != nil || !strings.Contains(out, "waiting on a startup prompt in its pane") {
		t.Errorf("result said %q %v", out, err)
	}
	team.Event(proto.Session{ID: a, Name: "helper", State: proto.StateIdle}, "")
	if out, _ := team.Result("lead", a); strings.Contains(out, "startup prompt") {
		t.Errorf("still reported at the prompt once started: %q", out)
	}
}

// A session working in a project folder of several repositories starts a
// helper's worktree in the repository named, or in the one holding the file
// it touched last, and is asked to name one when it has touched none.
func TestAHelpersWorktreeIsOfARepositoryOfTheFolder(t *testing.T) {
	root := gittest.MultiRepo(t)
	dir := t.TempDir()
	roles, err := OpenRoles(dir)
	if err != nil {
		t.Fatal(err)
	}
	team, err := Open(Options{StateDir: dir, Roles: roles, Checkout: &fakeCheckout{}, Project: func(string) (proto.Project, error) {
		return proto.Project{ID: "p", Root: root, SpawnUnasked: true}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	parent := lead
	parent.Checkout = root
	f := &fakeSessions{list: []proto.Session{parent}}
	team.Bind(f)
	spawn := func(p proto.Session, a SpawnArgs) (proto.SessionStartParams, error) {
		a.Task = "work"
		if _, err := team.Spawn(context.Background(), p, a); err != nil {
			return proto.SessionStartParams{}, err
		}
		return f.started[len(f.started)-1], nil
	}

	if _, err := spawn(parent, SpawnArgs{Worktree: "first"}); err == nil || !strings.Contains(err.Error(), "api, libs/shared, web") {
		t.Fatalf("with nothing touched: %v", err)
	}
	// A clone the folder's repositories leave out, such as a package's, is
	// passed over.
	parent.FilesTouched = []string{"notes.md", "web/app.ts", "libs/shared/x.go", "node_modules/dep/index.js", ".cache/clone/x", "notes2.md", "/elsewhere/y.go"}
	got, err := spawn(parent, SpawnArgs{Worktree: "touched"})
	if err != nil || got.Repo != "libs/shared" || got.Checkout != "" || got.NewBranch != "touched" {
		t.Fatalf("after touching files: %+v, %v", got.CheckoutParams, err)
	}
	// Where case is ignored, a repository named in another case is named
	// as it is on disk.
	name := "api"
	if _, err := os.Lstat(filepath.Join(root, "API")); err == nil {
		name = "API"
	}
	if got, err := spawn(parent, SpawnArgs{Worktree: "named", Repos: []string{name}}); err != nil || got.Repo != "api" {
		t.Fatalf("with a repository named: %+v, %v", got.CheckoutParams, err)
	}
	if got, err := spawn(parent, SpawnArgs{Repos: []string{"api"}}); err != nil || got.Repo != "" || got.Checkout != root {
		t.Fatalf("sharing the folder: %+v, %v", got.CheckoutParams, err)
	}
	// A name that is not a repository of the folder is refused before the
	// user is asked or git runs in it.
	started := len(f.started)
	for _, repo := range []string{"../" + filepath.Base(root), "libs", "missing", "api/.git", filepath.Join(root, "api")} {
		if _, err := spawn(parent, SpawnArgs{Worktree: "bad", Repos: []string{repo}}); err == nil {
			t.Errorf("repo %q was taken", repo)
		}
	}
	if len(f.started) != started {
		t.Errorf("helpers started with a bad repo: %+v", f.started[started:])
	}
	// A session in a repository's own checkout makes its worktree there.
	inRepo := parent
	inRepo.Checkout = filepath.Join(root, "web")
	if got, err := spawn(inRepo, SpawnArgs{Worktree: "own"}); err != nil || got.Repo != "" || got.Checkout != inRepo.Checkout {
		t.Fatalf("from a repository's checkout: %+v, %v", got.CheckoutParams, err)
	}
}

// byDir is a checkout whose commits, files and head are set per folder.
type byDir struct {
	head  map[string]string
	files map[string][]string
	log   map[string][]string
}

func (c byDir) Head(_ context.Context, dir string) (string, error) {
	return c.head[filepath.Base(dir)], nil
}
func (c byDir) Changes(_ context.Context, dir, base string) (string, []string, []string, error) {
	if base != c.head[filepath.Base(dir)] {
		return "", nil, nil, nil
	}
	return "login", c.log[filepath.Base(dir)], c.files[filepath.Base(dir)], nil
}
func (byDir) Hash(string, string) string { return "" }
func (c byDir) Made(_ context.Context, dir, _ string) ([]string, error) {
	return []string{"made-" + filepath.Base(dir)}, nil
}

// A helper given several repositories gets one branch in each, in a worktree
// set, and reports what it did in each, named by repository.
func TestAHelperInSeveralRepositoriesGetsAWorktreeSet(t *testing.T) {
	root := gittest.MultiRepo(t)
	dir := t.TempDir()
	roles, err := OpenRoles(dir)
	if err != nil {
		t.Fatal(err)
	}
	checkout := byDir{
		head:  map[string]string{"api": "a1", "web": "w1"},
		files: map[string][]string{"api": {"login.go"}, "web": {"login.ts", "form.ts"}},
		log:   map[string][]string{"api": {"a2 Check the cookie"}, "web": {}},
	}
	var made []string
	team, err := Open(Options{StateDir: dir, Roles: roles, Checkout: checkout, Made: func(ids []string, _ string) { made = ids },
		Project: func(string) (proto.Project, error) {
			return proto.Project{ID: "p", Root: root, SpawnUnasked: true}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSessions{list: []proto.Session{lead}}
	team.Bind(f)
	set := root + "-login"
	id, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "log in", Worktree: "login", Repos: []string{"web", "api", "web"}})
	if err != nil {
		t.Fatal(err)
	}
	got := f.started[0]
	if !slices.Equal(got.Repos, []string{"web", "api"}) || got.Repo != "" || got.Checkout != "" || got.NewBranch != "login" {
		t.Fatalf("started with %+v", got)
	}
	// The host starts it in the set's folder.
	team.mu.Lock()
	team.children[id].Checkout = set
	team.mu.Unlock()
	if h := team.Tree().Helpers[0]; !slices.Equal(h.Worktrees, []string{filepath.Join(set, "api"), filepath.Join(set, "web")}) {
		t.Fatalf("the helper's worktrees: %q", h.Worktrees)
	}

	finish(team, id, "done")
	res, err := team.Result(lead.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"branch: login", "api: a2 Check the cookie", "api/login.go", "web/form.ts", "web/login.ts"} {
		if !strings.Contains(res, want) {
			t.Errorf("the result lacks %q:\n%s", want, res)
		}
	}
	if !slices.Equal(made, []string{"made-api", "made-web"}) {
		t.Errorf("the commits made: %q", made)
	}

	nine := slices.Repeat([]string{"api", "web", "libs/shared"}, 3)
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x", Worktree: "many", Repos: nine}); err == nil || !strings.Contains(err.Error(), "at most 8") {
		t.Errorf("nine repositories named: %v", err)
	}
}

// A role names a provider there is, kept by its id; Anthropic is kept as
// none, and a provider there is not is refused.
func TestARoleNamesAProviderThereIs(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), false)
	team.providers = oneLocal{}
	srv := api.New(api.Options{})
	Register(srv, team, func(context.Context, string, string) {})
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)

	if e := c.Call("team.roles.save", proto.AgentRole{Name: "Checker", Provider: "gone"}, nil); e == nil || !strings.Contains(e.Message, `there is no provider "gone"`) {
		t.Fatalf("saved a role on a provider there is not: %v", e)
	}
	var list proto.RoleList
	if e := c.Call("team.roles.save", proto.AgentRole{Name: "Checker", Provider: "Local"}, &list); e != nil {
		t.Fatal(e)
	}
	if r := list.Roles[len(list.Roles)-1]; r.Name != "Checker" || r.Provider != "local" {
		t.Errorf("saved %+v, want the provider's id", r)
	}
	if e := c.Call("team.roles.save", proto.AgentRole{Name: "Prober", Provider: provider.DefaultID}, &list); e != nil {
		t.Fatal(e)
	}
	if r := list.Roles[len(list.Roles)-1]; r.Provider != "" {
		t.Errorf("Anthropic kept as %q", r.Provider)
	}
}

// A helper that runs out of Claude usage is reported to its parent as a
// finished one is, by wait, result and the handover, with what ran out and
// when it resets, so the parent can have it moved or wait.
func TestAHelperThatRanOutIsReportedWithItsLimit(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), true)
	a := start(t, team, "a")
	team.Event(proto.Session{ID: a, Name: "helper", State: proto.StateWorking}, "")
	resets := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	team.Event(proto.Session{ID: a, Name: "helper", State: proto.StateLimited,
		Limit: &proto.SessionLimit{Reason: proto.LimitRate, ResetsAt: resets.Unix()}}, "API Error: Rate limit reached")
	team.bg.Wait()
	want := "limited: Claude's usage limit is reached, until 2026-12-14T18:00:00Z"
	out, err := team.Wait(context.Background(), "lead", []string{a}, time.Minute)
	if err != nil || !strings.Contains(out, want) || !strings.Contains(out, "API Error: Rate limit reached") {
		t.Errorf("wait said %q %v", out, err)
	}
	if out, err := team.Result("lead", a); err != nil || !strings.Contains(out, want) {
		t.Errorf("result said %q %v", out, err)
	}

	b := start(t, team, "b")
	team.Event(proto.Session{ID: b, Name: "helper", State: proto.StateWorking}, "")
	team.Event(proto.Session{ID: b, Name: "helper", State: proto.StateLimited, Limit: &proto.SessionLimit{Reason: proto.LimitBilling}}, "")
	team.bg.Wait()
	if out := team.Handover("lead"); !strings.Contains(out, "limited: Claude's credit has run out.") {
		t.Errorf("handover said %q", out)
	}
}

// changesOf is g.Changes, failing the test when git could not answer.
func changesOf(t *testing.T, g Git, dir, base string) (branch string, commits, files []string) {
	t.Helper()
	branch, commits, files, err := g.Changes(context.Background(), dir, base)
	if err != nil {
		t.Fatal(err)
	}
	return branch, commits, files
}

// A lead that runs for weeks keeps the keepRead newest helpers whose answers
// it has read. An answer it has not read stays, and so does a helper that is
// a session of its own.
func TestALeadKeepsItsNewestReadHelpers(t *testing.T) {
	dir := t.TempDir()
	results := filepath.Join(dir, "results")
	if err := os.MkdirAll(results, 0o700); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	records := map[string]record{
		"unread":  {Result: proto.Result{SessionID: "unread", FinishedAt: start.Format(time.RFC3339)}, ParentID: lead.ID},
		"resumed": {Result: proto.Result{SessionID: "resumed", FinishedAt: start.Format(time.RFC3339), ReadByParent: true}, ParentID: lead.ID},
	}
	var want []string
	for i := range keepRead + 5 {
		id := fmt.Sprintf("h%02d", i)
		at := start.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		records[id] = record{Result: proto.Result{SessionID: id, FinishedAt: at, ReadByParent: true}, ParentID: lead.ID}
		if i >= 5 {
			want = append(want, id)
		}
	}
	for id, r := range records {
		b, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(results, id+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	roles, err := OpenRoles(dir)
	if err != nil {
		t.Fatal(err)
	}
	team, err := Open(Options{StateDir: dir, Roles: roles})
	if err != nil {
		t.Fatal(err)
	}
	team.Bind(&fakeSessions{list: []proto.Session{lead, {ID: "resumed"}}})
	var kept []string
	for _, h := range team.Tree().Helpers {
		kept = append(kept, h.SessionID)
	}
	slices.Sort(kept)
	want = append(want, "resumed", "unread")
	slices.Sort(want)
	if !slices.Equal(kept, want) {
		t.Fatalf("kept %v, want %v", kept, want)
	}
	if _, err := os.Stat(filepath.Join(results, "h00.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the oldest read helper's file was left: %v", err)
	}
}
