package testrun

import (
	"context"
	"github.com/jmwri/flockdeck/ide/internal/runs"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/gocmd"
	"github.com/jmwri/flockdeck/ide/proto"
)

type fakeRuns map[string]proto.RunConfig

func (fakeRuns) Environ(dir string, r proto.RunConfig) ([]string, error) { return runs.Environ(dir, r) }

func (f fakeRuns) Get(_, id string) (proto.RunConfig, error) {
	if c, ok := f[id]; ok {
		return c, nil
	}
	return proto.RunConfig{}, api.Errorf(proto.CodeNotFound, "gone")
}

// fakeGo answers with a fixed stream, or, with hang, one that ends only when
// stopped. It keeps what it was asked to run.
type fakeGo struct {
	stream string
	hang   bool
	mu     sync.Mutex
	asked  [][]string
	dirs   []string
	names  []string
	envs   [][]string
	// before, if set, is called with each start's arguments, as a test
	// command would write its reports.
	before func(args []string)
}

func (f *fakeGo) Start(dir, name string, args, env []string) (Proc, error) {
	f.mu.Lock()
	f.asked, f.dirs, f.names, f.envs = append(f.asked, args), append(f.dirs, dir), append(f.names, name), append(f.envs, env)
	f.mu.Unlock()
	if f.before != nil {
		f.before(args)
	}
	out, in := io.Pipe()
	p := &fakeProc{out: out, in: in}
	go func() {
		io.WriteString(in, f.stream)
		if !f.hang {
			in.Close()
		}
	}()
	return p, nil
}

type fakeProc struct {
	out     *io.PipeReader
	in      *io.PipeWriter
	once    sync.Once
	stopped atomic.Bool
}

func (p *fakeProc) Output() io.Reader { return p.out }
func (p *fakeProc) Wait() int         { return 1 }
func (p *fakeProc) Stop()             { p.stopped.Store(true); p.once.Do(func() { p.in.Close() }) }

type fixture struct {
	r      *Runner
	goTest *fakeGo
	dir    string
	said   chan proto.TestSummary
}

func newFixture(t *testing.T, goTest Programs) *fixture {
	t.Helper()
	f := &fixture{dir: t.TempDir(), said: make(chan proto.TestSummary, 1000)}
	f.goTest, _ = goTest.(*fakeGo)
	os.WriteFile(filepath.Join(f.dir, "go.mod"), []byte("module example.com/m\n\ngo 1.22\n"), 0o600)
	os.MkdirAll(filepath.Join(f.dir, "a"), 0o700)
	f.r = New(Deps{
		Runs: fakeRuns{
			"r1":    {ID: "r1", Name: "unit", Command: "go test -v ./... -run Old -args -flag"},
			"build": {ID: "build", Name: "build", Command: "go build ./..."},
			"env":   {ID: "env", Name: "env", Command: "go test ./...", EnvFile: "test.env", Env: []proto.EnvVar{{Name: "B", Value: "own"}}},
		},
		Resolve:   func(proto.CheckoutParams) (string, error) { return f.dir, nil },
		Folder:    files.Folder,
		Programs:  goTest,
		Record:    func(context.Context, string, string) {},
		Broadcast: func(_ string, data any) { f.said <- data.(proto.TestSummary) },
		Log:       log.New(io.Discard, "", 0),
	})
	// Every change is told, so a test can wait for one.
	f.r.every = 0
	t.Cleanup(f.r.Close)
	return f
}

// until waits for a summary in the state.
func (f *fixture) until(t *testing.T, state string) proto.TestSummary {
	t.Helper()
	for {
		select {
		case s := <-f.said:
			if s.State == state {
				return s
			}
		case <-time.After(time.Minute):
			t.Fatalf("no %s", state)
		}
	}
}

func TestARunReadsItsTestsIntoATree(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: stream})
	started, err := f.r.Start(context.Background(), proto.TestStartParams{ID: "r1", Command: "go test -v ./... -run Old -args -flag"})
	if err != nil {
		t.Fatal(err)
	}
	end := f.until(t, proto.TestDone)
	if end.Run != started.Run || end.Counts != (proto.TestCounts{Passed: 1, Failed: 2, Skipped: 1}) || end.ExitCode == nil || *end.ExitCode != 1 || end.Title != "unit" {
		t.Errorf("ended %+v", end)
	}
	if want := []string{"test", "-json", "./...", "-test.v", "-test.run", "Old", "-args", "-flag"}; !reflect.DeepEqual(f.goTest.asked[0], want) {
		t.Errorf("ran %q", f.goTest.asked[0])
	}
	tree := f.r.Status("")
	if len(tree.Nodes) != 6 || tree.Dirs["example.com/m/a"] != "a" || tree.Dirs["example.com/m/b"] != "b" || tree.Config != "r1" {
		t.Errorf("tree %+v", tree)
	}
	if out, err := f.r.Output(proto.TestOutputParams{Run: started.Run, Node: 4}); err != nil || !strings.Contains(out.Text, "a_test.go:12") {
		t.Errorf("output %+v, %v", out, err)
	}
	if _, err := f.r.Output(proto.TestOutputParams{Run: "other", Node: 4}); err == nil {
		t.Error("another run's output was read")
	}

	// A rerun picks only packages the run listed.
	for _, pkg := range []string{"../x", "example.com/m/c"} {
		if _, err := f.r.Start(context.Background(), proto.TestStartParams{ID: "r1", Command: "go test -v ./... -run Old -args -flag", Only: []proto.TestPick{{Package: pkg, Test: "TestX"}}}); err == nil {
			t.Errorf("%s was rerun", pkg)
		}
	}
	if len(f.goTest.asked) != 1 {
		t.Errorf("go ran %q", f.goTest.asked)
	}
	if _, err := f.r.Start(context.Background(), proto.TestStartParams{ID: "r1", Command: "go test -v ./... -run Old -args -flag", Only: []proto.TestPick{{Package: "example.com/m/b"}}}); err != nil {
		t.Errorf("a package of the run: %v", err)
	}
}

// A configuration's env file and variables reach the test command; one test
// run from the editor, which has no configuration, gets none.
func TestARunGetsItsConfigurationsEnvironment(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: stream})
	os.WriteFile(filepath.Join(f.dir, "test.env"), []byte("A=1\nB=file\n"), 0o600)
	if _, err := f.r.Start(context.Background(), proto.TestStartParams{ID: "env", Command: "go test ./..."}); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.TestDone)
	if _, err := f.r.StartOne(context.Background(), proto.TestStartOneParams{Dir: "a", Test: "TestA"}); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.TestDone)
	if want := [][]string{{"A=1", "B=file", "B=own"}, nil}; !reflect.DeepEqual(f.goTest.envs, want) {
		t.Errorf("env %q", f.goTest.envs)
	}
	os.Remove(filepath.Join(f.dir, "test.env"))
	if _, err := f.r.Start(context.Background(), proto.TestStartParams{ID: "env", Command: "go test ./..."}); err == nil {
		t.Error("ran without its env file")
	}
}

func TestPickedTestsRunAloneWithTheirOwnRun(t *testing.T) {
	c, _ := gocmd.Parse("go test -v ./... -run Old -skip Slow -args -flag")
	cases := []struct {
		only []proto.TestPick
		want []string
	}{
		{[]proto.TestPick{{Package: "example.com/m/a", Test: "TestTable/empty case"}},
			[]string{"test", "-json", "example.com/m/a", "-test.v", "-run", `^TestTable$/^empty case$`, "-args", "-flag"}},
		{[]proto.TestPick{{Package: "example.com/m/a", Test: "TestA/x"}, {Package: "example.com/m/b", Test: "TestB"}, {Package: "example.com/m/a", Test: "TestA/y"}},
			[]string{"test", "-json", "example.com/m/a", "example.com/m/b", "-test.v", "-run", `^(TestA|TestB)$`, "-args", "-flag"}},
		{[]proto.TestPick{{Package: "example.com/m/a"}},
			[]string{"test", "-json", "example.com/m/a", "-test.v", "-args", "-flag"}},
	}
	for _, k := range cases {
		got, err := testArgs(c, k.only)
		if err != nil || !reflect.DeepEqual(got, k.want) {
			t.Errorf("%+v: %q, %v", k.only, got, err)
		}
	}
	for _, bad := range []proto.TestPick{{Package: "-exec=evil"}, {Package: ""}, {Package: "a b"}, {Package: "p", Test: strings.Repeat("x", 1001)}} {
		if _, err := testArgs(c, []proto.TestPick{bad}); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

func TestWhatTheRunnerRefuses(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: stream})
	ctx := context.Background()
	for _, p := range []proto.TestStartParams{
		{ID: "r1", Command: "go test ./other"},
		{ID: "build", Command: "go build ./..."},
		{ID: "gone", Command: "go test"},
	} {
		if _, err := f.r.Start(ctx, p); err == nil {
			t.Errorf("%+v started", p)
		}
	}
	for _, p := range []proto.TestStartOneParams{{Dir: "a", Test: "helper"}, {Dir: "a", Test: "TestX$|.*"}, {Dir: "../out", Test: "TestX"}} {
		if _, err := f.r.StartOne(ctx, p); err == nil {
			t.Errorf("%+v started", p)
		}
	}
	if len(f.goTest.asked) != 0 {
		t.Errorf("go ran %q", f.goTest.asked)
	}
}

func TestOneTestRunsInItsFolder(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: stream})
	if _, err := f.r.StartOne(context.Background(), proto.TestStartOneParams{Dir: "a", Test: "TestTable/empty"}); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.TestDone)
	if want := []string{"test", "-json", ".", "-run", "^TestTable$/^empty$"}; !reflect.DeepEqual(f.goTest.asked[0], want) || f.goTest.dirs[0] != filepath.Join(f.dir, "a") {
		t.Errorf("ran %q in %s", f.goTest.asked[0], f.goTest.dirs[0])
	}
	if tree := f.r.Status(""); tree.Dir != "a" || tree.Folder != "a" || tree.Config != "" {
		t.Errorf("ran %+v", tree)
	}
}

// Stop ends the run, and what was running is stopped; a new run ends the last.
func TestStoppingARun(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: `{"Action":"run","Package":"p","Test":"TestHang"}` + "\n", hang: true})
	ctx := context.Background()
	first, _ := f.r.Start(ctx, proto.TestStartParams{ID: "r1", Command: "go test -v ./... -run Old -args -flag"})
	second, _ := f.r.Start(ctx, proto.TestStartParams{ID: "r1", Command: "go test -v ./... -run Old -args -flag"})
	if s := f.until(t, proto.TestStopped); s.Run != first.Run {
		t.Errorf("stopped %+v", s)
	}
	for s := f.until(t, proto.TestRunning); s.Run != second.Run || s.Counts.Running != 1; s = f.until(t, proto.TestRunning) {
	}
	if err := f.r.Stop(proto.TestRunParams{Run: second.Run}); err != nil {
		t.Fatal(err)
	}
	tree := f.r.Status("")
	if tree.Summary.State != proto.TestStopped || tree.Nodes[1].State != proto.TestStopped {
		t.Errorf("after stopping %+v", tree)
	}
}

// The real go command, on a module of one passing and one failing test.
func TestWithTheGoCommand(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on the PATH")
	}
	f := newFixture(t, Exec{})
	os.WriteFile(filepath.Join(f.dir, "a", "a_test.go"), []byte(`package a

import "testing"

func TestOK(t *testing.T) {}

func TestBad(t *testing.T) {
	t.Run("sub", func(t *testing.T) { t.Error("broken") })
}
`), 0o600)
	r := f.r
	r.d.Runs = fakeRuns{"r1": {ID: "r1", Name: "unit", Command: "go test ./a"}}
	if _, err := r.Start(context.Background(), proto.TestStartParams{ID: "r1", Command: "go test ./a"}); err != nil {
		t.Fatal(err)
	}
	end := f.until(t, proto.TestDone)
	if end.Counts != (proto.TestCounts{Passed: 1, Failed: 2}) || *end.ExitCode != 1 {
		t.Fatalf("ended %+v", end)
	}
	tree := r.Status("")
	var sub proto.TestNode
	for _, n := range tree.Nodes {
		if n.Test == "TestBad/sub" {
			sub = n
		}
	}
	out, _ := r.Output(proto.TestOutputParams{Run: end.Run, Node: sub.ID})
	if sub.State != proto.TestFailed || !strings.Contains(out.Text, "a_test.go:8: broken") || tree.Dirs["example.com/m/a"] != "a" {
		t.Errorf("sub %+v, output %q, dirs %v", sub, out.Text, tree.Dirs)
	}
}

// slowGo starts a hanging fake go test slowly, as a real start takes a moment,
// and keeps every process it started.
type slowGo struct {
	fakeGo
	mu    sync.Mutex
	procs []*fakeProc
}

func (s *slowGo) Start(dir, name string, args, env []string) (Proc, error) {
	time.Sleep(20 * time.Millisecond)
	p, err := s.fakeGo.Start(dir, name, args, env)
	s.mu.Lock()
	s.procs = append(s.procs, p.(*fakeProc))
	s.mu.Unlock()
	return p, err
}

// Runs started together, as a rerun on save beside a click, leave one run
// going: each new start ends the one before. Starting both at once left the
// first's tests running where Stop could not reach them.
func TestRunsStartedTogetherLeaveOneRunning(t *testing.T) {
	g := &slowGo{fakeGo: fakeGo{stream: stream, hang: true}}
	f := newFixture(t, g)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.r.Start(context.Background(), proto.TestStartParams{ID: "r1", Command: "go test -v ./... -run Old -args -flag"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	running := 0
	for _, p := range g.procs {
		if !p.stopped.Load() {
			running++
		}
	}
	if len(g.procs) != 4 || running != 1 {
		t.Fatalf("%d of %d runs still running, want 1", running, len(g.procs))
	}
}
