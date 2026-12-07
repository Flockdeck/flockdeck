package spawn

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// fakeSessions starts nothing.
type fakeSessions struct {
	mu      sync.Mutex
	list    []proto.Session
	started []proto.SessionStartParams
	asking  []string
}

func (f *fakeSessions) Asking(id string, asking bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asking = append(f.asking, fmt.Sprint(id, " ", asking))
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
	s := proto.Session{ID: fmt.Sprintf("c%d", len(f.started)+1), ParentID: parent, Name: p.Prompt, RoleID: p.RoleID,
		Checkout: p.Checkout, State: proto.StateWorking, PID: 1}
	f.started = append(f.started, p)
	f.list = append(f.list, s)
	return s, nil
}

var lead = proto.Session{ID: "lead", LaunchID: "L", RoleID: "manager", Name: "Lead", ProjectID: "p", State: proto.StateWorking, PID: 1}

func newTeam(t *testing.T, dir string, unasked bool) (*Team, *fakeSessions) {
	t.Helper()
	roles, err := OpenRoles(dir)
	if err != nil {
		t.Fatal(err)
	}
	team, err := Open(Options{StateDir: dir, Roles: roles, Project: func(string) (proto.Project, error) {
		return proto.Project{ID: "p", SpawnUnasked: unasked}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSessions{list: []proto.Session{lead}}
	team.Bind(f)
	return team, f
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
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x"}); err == nil {
		t.Fatal("a fifth helper started")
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

func TestToolsOverMCP(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), true)
	srv := httptest.NewServer(team.Handler("secret"))
	defer srv.Close()
	run := func(token, launch, session string) []map[string]any {
		t.Setenv(envToken, token)
		t.Setenv(envLaunch, launch)
		in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"spawn","arguments":{"task":"x"}}}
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

func TestAHelperGetsItsParentsModeAndAReadableTask(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "tidy ‮ up"}); err == nil {
		t.Fatal("a task with hidden characters")
	}
	planning := lead
	planning.PermissionMode = "plan"
	if _, err := team.Spawn(context.Background(), planning, SpawnArgs{Task: "one\ntwo"}); err != nil {
		t.Fatal(err)
	}
	if got := f.started[len(f.started)-1].PermissionMode; got != "plan" {
		t.Fatalf("mode %q", got)
	}
}

// A bypass session switched to plan starts no bypass helpers.
func TestAHelperGetsTheModeItsParentIsInNow(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	switched := lead
	switched.PermissionMode, switched.Mode = "bypassPermissions", "plan"
	if _, err := team.Spawn(context.Background(), switched, SpawnArgs{Task: "look"}); err != nil {
		t.Fatal(err)
	}
	if got := f.started[len(f.started)-1].PermissionMode; got != "plan" {
		t.Fatalf("mode %q", got)
	}
}

// A helper that shares its parent's folder reports what changed while it ran,
// not what another session had left uncommitted there before it started. Seen
// in the real Claude test: a helper that only answered "banana" listed the
// parent session's main.go and out.txt as its own changes.
func TestASharedFolderHelperReportsOnlyItsOwnChanges(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	write("left.go", "package a\n")
	write("edited.go", "package a\n")
	write("gone.go", "package a\n")
	git("add", "-A")
	git("commit", "-qm", "init")
	// Before the helper starts: another session's uncommitted work.
	write("left.go", "package a // parent\n")
	write("edited.go", "package a // parent\n")
	write("parent.txt", "parent\n")
	if err := os.Remove(filepath.Join(root, "gone.go")); err != nil {
		t.Fatal(err)
	}

	team, _ := newTeam(t, t.TempDir(), true)
	parent := lead
	parent.Checkout = root
	id, err := team.Spawn(context.Background(), parent, SpawnArgs{Task: "a"})
	if err != nil {
		t.Fatal(err)
	}
	// The helper changes a file the parent had changed, and adds one.
	write("edited.go", "package a // helper\n")
	write("helper.txt", "helper\n")
	finish(team, id, "done")

	r := team.Results("lead").Results
	if len(r) != 1 {
		t.Fatalf("%+v", r)
	}
	got := slices.Sorted(slices.Values(r[0].Files))
	if want := []string{"edited.go", "helper.txt"}; !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
}

// A helper asked for with no model, of a role with none, runs on the model its
// parent runs on, not Claude's default. Seen in the real Claude test.
func TestAHelperWithNoModelTakesItsParents(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	cheap := lead
	cheap.Model = "haiku"
	if _, err := team.Spawn(context.Background(), cheap, SpawnArgs{Task: "look"}); err != nil {
		t.Fatal(err)
	}
	if got := f.started[len(f.started)-1].Model; got != "haiku" {
		t.Fatalf("model %q", got)
	}
	if _, err := team.Spawn(context.Background(), cheap, SpawnArgs{Task: "look", Model: "sonnet"}); err != nil {
		t.Fatal(err)
	}
	if got := f.started[len(f.started)-1].Model; got != "sonnet" {
		t.Fatalf("chosen model %q", got)
	}
}
