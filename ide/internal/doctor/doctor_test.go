package doctor

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/claude"
	"github.com/jmwri/flockdeck/ide/internal/redact/redacttest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// line is what a test expects of one line: its status, and words its detail
// holds.
type line struct {
	status proto.DoctorStatus
	detail string
}

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

func TestEachCheckSaysWhatItFound(t *testing.T) {
	roomy := fakeFolder{path: "/data", private: true, free: 50 << 30}
	cases := []struct {
		name  string
		check Check
		want  []line
	}{
		{"Claude Code missing", Claude{Code: fakeClaude{}}, []line{{proto.DoctorFail, "not found"}}},
		{"Claude Code silent", Claude{Code: fakeClaude{Installed: true}}, []line{{proto.DoctorFail, "version could not be read"}}},
		{"Claude Code too old", Claude{Code: fakeClaude{Installed: true, Version: "2.1.100"}}, []line{{proto.DoctorFail, "2.1.100 is older than 2.1.269"}}},
		{"Claude Code signed in", Claude{Code: fakeClaude{Installed: true, Version: "2.1.300", SignedIn: yes()}}, []line{{proto.DoctorOK, "2.1.300"}, {proto.DoctorOK, "signed in"}}},
		{"Claude Code signed out", Claude{Code: fakeClaude{Installed: true, Version: "2.1.300", SignedIn: no()}}, []line{{proto.DoctorOK, "2.1.300"}, {proto.DoctorFail, "signed out"}}},
		{"Claude Code sign-in unknown", Claude{Code: fakeClaude{Installed: true, Version: "2.1.300"}}, []line{{proto.DoctorOK, "2.1.300"}}},

		{"git missing", Git{fakeGit{err: errFake}}, []line{{proto.DoctorFail, "fake failure"}}},
		{"git found", Git{fakeGit{version: "2.47.1"}}, []line{{proto.DoctorOK, "2.47.1"}}},

		{"host running", Host{fakeHost{Running: true, Port: 51234}}, []line{{proto.DoctorOK, "port 51234"}}},
		{"host stopped", Host{fakeHost{}}, []line{{proto.DoctorWarn, "not running"}}},
		{"port taken", Host{fakeHost{Other: true, Port: 8080}}, []line{{proto.DoctorFail, "another program is answering on port 8080"}}},

		{"data folder fine", DataFolder{roomy}, []line{{proto.DoctorOK, "/data"}}},
		{"data folder read-only", DataFolder{fakeFolder{path: "/data", writable: errFake, private: true}}, []line{{proto.DoctorFail, "/data cannot be written"}}},
		{"data folder open to others", DataFolder{fakeFolder{path: "/data"}}, []line{{proto.DoctorWarn, "other users can open /data"}}},
		{"data folder permissions unread", DataFolder{fakeFolder{path: "/data", permissions: errFake}}, []line{{proto.DoctorWarn, "could not be read"}}},
		{"data folder with a file moved aside", DataFolder{fakeFolder{path: "/data", private: true, aside: []string{"/data/sessions.json.damaged-1"}}}, []line{{proto.DoctorOK, "/data"}, {proto.DoctorWarn, "moved aside: /data/sessions.json.damaged-1"}}},

		{"disk roomy", DiskSpace{roomy}, []line{{proto.DoctorOK, "50.0 GB free"}}},
		{"disk low", DiskSpace{fakeFolder{free: 3 << 30}}, []line{{proto.DoctorWarn, "3.0 GB free"}}},
		{"disk full", DiskSpace{fakeFolder{free: 200 << 20}}, []line{{proto.DoctorFail, "0.2 GB free"}}},
		{"disk unread", DiskSpace{fakeFolder{freeErr: errFake}}, []line{{proto.DoctorWarn, "could not be read"}}},

		{"autostart on", StartAtSignIn{fakeLoginItem{on: true}}, []line{{proto.DoctorOK, "on"}}},
		{"autostart off", StartAtSignIn{fakeLoginItem{}}, []line{{proto.DoctorOK, "off"}}},
		{"autostart unread", StartAtSignIn{fakeLoginItem{err: errFake}}, []line{{proto.DoctorWarn, "could not be read"}}},

		{"remote off", Relay{fakeRelay{}}, []line{{proto.DoctorOK, "remote access is off"}}},
		{"remote setting unread", Relay{fakeRelay{setErr: errFake}}, []line{{proto.DoctorWarn, "could not be read"}}},
		{"relay unreachable", Relay{fakeRelay{set: RemoteSettings{Enabled: true, Relay: "https://relay.example:8443"}, pingErr: errFake}}, []line{{proto.DoctorFail, "relay.example:8443 did not answer"}}},
		{"relay fine", Relay{fakeRelay{set: RemoteSettings{Enabled: true, Relay: "https://relay.example"}, ping: Ping{Took: 120 * time.Millisecond, Skew: 300 * time.Millisecond}}},
			[]line{{proto.DoctorOK, "relay.example answered in 120 ms"}, {proto.DoctorOK, "within 1s of the relay"}}},
		{"relay slow", Relay{fakeRelay{set: RemoteSettings{Enabled: true, Relay: "https://relay.example"}, ping: Ping{Took: 3 * time.Second}}},
			[]line{{proto.DoctorWarn, "answered in 3000 ms"}, {proto.DoctorOK, "within"}}},
		{"clock behind", Relay{fakeRelay{set: RemoteSettings{Enabled: true, Relay: "https://relay.example"}, ping: Ping{Skew: 2 * time.Minute}}},
			[]line{{proto.DoctorOK, "answered"}, {proto.DoctorWarn, "2m0s behind the relay"}}},
		{"clock far ahead", Relay{fakeRelay{set: RemoteSettings{Enabled: true, Relay: "https://relay.example"}, ping: Ping{Skew: -10 * time.Minute}}},
			[]line{{proto.DoctorOK, "answered"}, {proto.DoctorFail, "10m0s ahead of the relay"}}},

		{"development build", Updates{fakeUpdater{Version: "dev"}}, []line{{proto.DoctorOK, "not a release"}}},
		{"update staged", Updates{fakeUpdater{Version: "v1.0.12", Released: true, Daily: true, Staged: "v1.0.13"}}, []line{{proto.DoctorWarn, "v1.0.13 is downloaded"}}},
		{"update out", Updates{fakeUpdater{Version: "v1.0.12", Released: true, Daily: true, Latest: "v1.0.13"}}, []line{{proto.DoctorWarn, "v1.0.13 is out"}}},
		{"up to date", Updates{fakeUpdater{Version: "v1.0.12", Released: true, Daily: true}}, []line{{proto.DoctorOK, "checked daily"}}},
		{"daily check off", Updates{fakeUpdater{Version: "v1.0.12", Released: true}}, []line{{proto.DoctorOK, "daily check off"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expect(t, c.check.Run(context.Background()), c.want)
		})
	}
}

func TestProjectsAreCheckedFolderByFolder(t *testing.T) {
	gopls := LanguageServer{Language: "go", Program: "gopls"}
	tsls := LanguageServer{Language: "typescript", Program: "typescript-language-server", Missing: "typescript-language-server is not installed. Install it with: npm install -g typescript-language-server"}
	asked := map[string][]string{}
	w := fakeWorkspace{
		projects: []proto.Project{
			{Name: "api", Root: "/src/api"},
			{Name: "all", Root: "/src/all"},
			{Name: "one", Root: "/src/one"},
			{Name: "notes", Root: "/src/notes"},
			{Name: "gone", Root: "/src/gone"},
			{Name: "file", Root: "/src/file"},
		},
		folders: map[string]ProjectFolder{
			"/src/api":   {Exists: true, Repos: []string{""}},
			"/src/all":   {Exists: true, Repos: []string{"web", "server"}},
			"/src/one":   {Exists: true, Repos: []string{"web"}},
			"/src/notes": {Exists: true},
			"/src/file":  {Exists: true, NotDir: true},
		},
		servers: map[string][]LanguageServer{"/src/api": {gopls}, "/src/all": {gopls, tsls}},
		asked:   asked,
	}
	expect(t, Projects{w}.Run(context.Background()), []line{
		{proto.DoctorOK, "/src/api, a git repository"},
		{proto.DoctorOK, "gopls"},
		{proto.DoctorOK, "a folder of 2 git repositories"},
		{proto.DoctorOK, "gopls"},
		{proto.DoctorWarn, "typescript-language-server cannot start"},
		{proto.DoctorOK, "a folder of 1 git repository"},
		{proto.DoctorWarn, "holds no git repository"},
		{proto.DoctorFail, "/src/gone is not there"},
		{proto.DoctorFail, "is a file"},
	})
	if got := strings.Join(asked["/src/all"], ","); got != "web,server" {
		t.Errorf("the servers for a folder of repositories were looked for in %q, want each repository", got)
	}
	if _, ok := asked["/src/gone"]; ok {
		t.Error("the servers were looked for in a folder that is not there")
	}
}

func TestAnEmptyOrUnreadableProjectListIsSaid(t *testing.T) {
	expect(t, Projects{fakeWorkspace{}}.Run(context.Background()), []line{{proto.DoctorOK, "none open"}})
	expect(t, Projects{fakeWorkspace{err: errFake}}.Run(context.Background()), []line{{proto.DoctorFail, "could not be read"}})
}

func TestTheRelayIsAskedOnlyWhenRemoteAccessIsOn(t *testing.T) {
	var pinged string
	Relay{fakeRelay{set: RemoteSettings{Relay: "https://relay.example"}, pinged: &pinged}}.Run(context.Background())
	if pinged != "" {
		t.Fatalf("the relay was asked with remote access off")
	}
	Relay{fakeRelay{set: RemoteSettings{Enabled: true, Relay: "https://relay.example"}, pinged: &pinged}}.Run(context.Background())
	if pinged != "https://relay.example" {
		t.Fatalf("pinged %q, want the configured relay", pinged)
	}
}

// stuck is a check that answers only when ctx ends, and then too late.
type stuck struct{ released chan struct{} }

func (stuck) Name() string { return "Stuck" }
func (s stuck) Run(context.Context) []proto.DoctorCheck {
	<-s.released
	return nil
}

func TestACheckThatDoesNotAnswerIsReportedAndTheRestKeepTheirOrder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := stuck{released: make(chan struct{})}
	defer close(s.released)
	git := Git{fakeGit{version: "2.47.1"}}
	login := StartAtSignIn{fakeLoginItem{on: true}}
	// Time runs out once the two quick checks have handed over their lines:
	// waiting only for their Run to return would race the hand-over.
	handed := make(chan int, 3)
	done := make(chan []proto.DoctorCheck)
	go func() { done <- run(ctx, []Check{git, s, login}, func(i int) { handed <- i }) }()
	<-handed
	<-handed
	cancel()
	lines := <-done
	expect(t, lines, []line{{proto.DoctorOK, "2.47.1"}, {proto.DoctorWarn, "did not answer"}, {proto.DoctorOK, "on"}})
	if lines[1].Name != "Stuck" {
		t.Errorf("the late check's line is named %q", lines[1].Name)
	}
}

func TestClaudeFixesNameTheInstallPageAndTheSignInCommand(t *testing.T) {
	missing := Claude{Code: fakeClaude{}}.Run(context.Background())
	if len(missing) != 1 || !strings.Contains(missing[0].Fix, claude.SetupURL) {
		t.Errorf("missing Claude Code's fix is %q", missing[0].Fix)
	}
	out := Claude{Code: fakeClaude{Installed: true, Version: "2.1.300", SignedIn: no()}}.Run(context.Background())
	if len(out) != 2 || !strings.Contains(out[1].Fix, "claude auth login") {
		t.Errorf("signed out's fix is %q", out[len(out)-1].Fix)
	}
}

func TestTheReportPrintsAFixUnderEachProblem(t *testing.T) {
	var out bytes.Buffer
	Print(&out, []proto.DoctorCheck{
		ok("git", "2.47.1"),
		fail("Claude Code", "not found on PATH", "Install Claude Code, then restart Flockdeck."),
	})
	want := "ok    git: 2.47.1\n" +
		"fail  Claude Code: not found on PATH\n" +
		"      Install Claude Code, then restart Flockdeck.\n"
	if out.String() != want {
		t.Fatalf("printed\n%s\nwant\n%s", out.String(), want)
	}
	if Failed([]proto.DoctorCheck{ok("a", ""), warn("b", "", "x")}) {
		t.Error("a warn counted as a fail")
	}
	if !Failed([]proto.DoctorCheck{ok("a", ""), fail("b", "", "x")}) {
		t.Error("a fail was not counted")
	}
}

func TestEveryStandardCheckRunsInReportOrder(t *testing.T) {
	r := Examine(context.Background(), "v1.0.13", healthy())
	var names []string
	for _, l := range r.Checks {
		names = append(names, l.Name)
	}
	want := "Claude Code,git,Host,Data folder,Disk space,Start at sign-in,Relay,Updates,Projects"
	if got := strings.Join(names, ","); got != want || r.Version != "v1.0.13" || r.OS == "" {
		t.Fatalf("report %+v, names %s", r, got)
	}
}

func expect(t *testing.T, got []proto.DoctorCheck, want []line) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Status != w.status || !strings.Contains(g.Detail, w.detail) {
			t.Errorf("line %d = %s %q, want %s with %q", i, g.Status, g.Detail, w.status, w.detail)
		}
		if (g.Status == proto.DoctorOK) != (g.Fix == "") {
			t.Errorf("line %d (%s) has fix %q: every warn and fail says what to do, and an ok says nothing", i, g.Status, g.Fix)
		}
		if g.Name == "" {
			t.Errorf("line %d has no name", i)
		}
	}
}

// A report is pasted into bug reports, so the home folder, which names the
// account, is shown as ~ in every detail and fix, however a path spells it.
// A folder that only starts with the same letters is left as it is.
func TestTheReportShowsTheHomeFolderAsTilde(t *testing.T) {
	s := healthy()
	s.Home = `C:\Users\Jo`
	s.Folder = fakeFolder{path: `C:\Users\Jo\AppData\Roaming\flockdeck-ide`, private: true, free: 3 << 30}
	s.Workspace = fakeWorkspace{
		projects: []proto.Project{{Name: "app", Root: "c:/users/jo/src/app"}, {Name: "shared", Root: `C:\Users\Joe\shared`}},
	}
	lines := Examine(context.Background(), "v1.0.13", s).Checks
	got := map[string]proto.DoctorCheck{}
	for _, l := range lines {
		got[l.Name] = l
		if text := strings.ToLower(l.Detail + " " + l.Fix); strings.Contains(text, `users\jo\`) || strings.Contains(text, "users/jo/") {
			t.Errorf("%s shows the home folder: %+v", l.Name, l)
		}
	}
	if d := got["Data folder"].Detail; d != `~\AppData\Roaming\flockdeck-ide` {
		t.Errorf("Data folder = %q", d)
	}
	if f := got["Disk space"].Fix; !strings.Contains(f, `~\AppData`) {
		t.Errorf("Disk space fix = %q", f)
	}
	if d := got["Project app"].Detail; !strings.HasPrefix(d, "~/src/app") {
		t.Errorf("Project app = %q", d)
	}
	if d := got["Project shared"].Detail; !strings.HasPrefix(d, `C:\Users\Joe\shared`) {
		t.Errorf("Project shared = %q, a folder beside home changed", d)
	}
}

// slowFolders is a workspace whose folders each take until release to look
// at, or until the run's time is up, and which counts those looked at.
type slowFolders struct {
	fakeWorkspace
	release chan struct{}
	looked  *atomic.Int32
}

func (s slowFolders) Folder(ctx context.Context, root string) ProjectFolder {
	s.looked.Add(1)
	select {
	case <-ctx.Done():
	case <-s.release:
	}
	return ProjectFolder{Exists: true}
}

// Nothing a report started outlives it: once the run's time is up, the
// projects check looks at no further folder and ends, though the folder it
// was looking at answers only later.
func TestAReportThatRunsOutOfTimeLeavesNoCheckRunning(t *testing.T) {
	w := slowFolders{release: make(chan struct{}), looked: &atomic.Int32{}}
	w.projects = []proto.Project{{Name: "a", Root: "/a"}, {Name: "b", Root: "/b"}, {Name: "c", Root: "/c"}}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	check := Projects{w}
	go func() {
		defer close(ended)
		check.Run(ctx)
	}()
	for w.looked.Load() == 0 {
		runtime.Gosched()
	}
	cancel()
	close(w.release)
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the projects check went on after the run's time was up")
	}
	if n := w.looked.Load(); n != 1 {
		t.Errorf("%d folders were looked at, want only the one under way when time was up", n)
	}
}

// Any key Claude Code signs in with counts as signed in, without being
// tried: one the whole computer has makes the sign-in line ok, and one saved
// for a project gives that project a line saying so.
func TestAnAPIKeyCountsAsSignedIn(t *testing.T) {
	expect(t, Claude{Code: fakeClaude{Installed: true, Version: "2.1.300", SignedIn: no(), APIKey: true}}.Run(context.Background()),
		[]line{{proto.DoctorOK, "2.1.300"}, {proto.DoctorOK, "an API key is set"}})
	expect(t, Claude{Code: fakeClaude{Installed: true, Version: "2.1.300", APIKey: true}}.Run(context.Background()),
		[]line{{proto.DoctorOK, "2.1.300"}, {proto.DoctorOK, "an API key is set"}})

	w := fakeWorkspace{
		projects: []proto.Project{{ID: "k", Name: "keyed", Root: "/src/keyed"}, {ID: "o", Name: "other", Root: "/src/other"}},
		folders:  map[string]ProjectFolder{"/src/keyed": {Exists: true, Repos: []string{""}}, "/src/other": {Exists: true, Repos: []string{""}}},
		keyed:    map[string]bool{"k": true},
	}
	lines := Projects{w}.Run(context.Background())
	expect(t, lines, []line{
		{proto.DoctorOK, "a git repository"},
		{proto.DoctorOK, "an API key is set for this project"},
		{proto.DoctorOK, "a git repository"},
	})
	if lines[1].Name != "Claude sign-in in keyed" {
		t.Errorf("the key's line is named %q", lines[1].Name)
	}
}

// Signed out with a key saved only for some projects, sessions start in
// those: the machine's line warns and names them, so the report does not fail.
func TestSignedOutWithAProjectKeyWarnsAndNamesTheProjects(t *testing.T) {
	w := fakeWorkspace{
		projects: []proto.Project{{ID: "a", Name: "api"}, {ID: "o", Name: "other"}, {ID: "w", Name: "web"}},
		keyed:    map[string]bool{"a": true, "w": true},
	}
	lines := Claude{Code: fakeClaude{Installed: true, Version: "2.1.300", SignedIn: no()}, Keys: w}.Run(context.Background())
	expect(t, lines, []line{{proto.DoctorOK, "2.1.300"}, {proto.DoctorWarn, "signed out; sessions start only in api and web, which have an API key saved"}})

	w.keyed = nil
	expect(t, Claude{Code: fakeClaude{Installed: true, Version: "2.1.300", SignedIn: no()}, Keys: w}.Run(context.Background()),
		[]line{{proto.DoctorOK, "2.1.300"}, {proto.DoctorFail, "signed out"}})
}

// A check's detail is often a program's error, which may hold a secret; the
// report, sent to support, holds none.
func TestTheReportHoldsNoSecret(t *testing.T) {
	for _, secret := range redacttest.Secrets {
		s := healthy()
		s.Git = fakeGit{err: errors.New(secret.Line)}
		var text strings.Builder
		for _, l := range Examine(context.Background(), "v1.0.13", s).Checks {
			text.WriteString(l.Detail + "\n" + l.Fix + "\n")
		}
		redacttest.Leaked(t, text.String())
	}
}
