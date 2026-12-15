// Package testrun runs tests the way a JetBrains IDE's test runner does: a
// go test, node --test, vitest or pytest run configuration, or one Go test from the
// editor, run with a machine-readable reporter and read into a tree of
// packages (for JavaScript, files), tests and subtests with their output.
// The trust rule is the run configurations': an Owner runs what it was shown,
// and nothing in the repository says what runs.
package testrun

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/gocmd"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Programs starts a program, such as go or node, with the arguments given, in
// dir, with env added to the host's environment.
type Programs interface {
	Start(dir, name string, args, env []string) (Proc, error)
}

// Proc is a started test command: its output, stdout and stderr together,
// which ends when it does.
type Proc interface {
	Output() io.Reader
	// Wait waits for the end and gives the exit code, or -1 if it has none.
	Wait() int
	// Stop ends it and what it started.
	Stop()
}

// Runs finds a project's run configurations.
type Runs interface {
	Get(project, runID string) (proto.RunConfig, error)
	// Environ is what a configuration adds to the environment it runs in.
	Environ(dir string, r proto.RunConfig) ([]string, error)
}

// Deps are what the runner uses.
type Deps struct {
	Runs      Runs
	Resolve   func(proto.CheckoutParams) (string, error)
	Folder    func(dir, p string) (string, error)
	Programs  Programs
	Record    func(ctx context.Context, action, target string)
	Broadcast func(event string, data any)
	Log       *log.Logger
}

// Runner keeps each project's latest run.
type Runner struct {
	d     Deps
	every time.Duration // the least time between two tests.changed of a run

	// starting is held while a run is started, from ending the one before to
	// listing the new one, so two started together cannot both end the same
	// run and leave one of theirs running unlisted, where Stop cannot reach it.
	starting sync.Mutex

	mu      sync.Mutex
	runs    map[string]*run                     // by project
	history map[string][]proto.TestHistoryEntry // by project, newest first
	now     func() time.Time
}

// New returns a runner with no runs.
func New(d Deps) *Runner {
	if d.Log == nil {
		d.Log = log.Default()
	}
	return &Runner{d: d, every: 250 * time.Millisecond, runs: map[string]*run{}, history: map[string][]proto.TestHistoryEntry{}, now: time.Now}
}

type run struct {
	dir string // the checkout
	// What ran: the configuration, or a one-test run's folder, and the
	// folder go test ran in, relative to the checkout.
	config, oneDir, folder string
	proc                   Proc
	started                time.Time
	reader                 reader
	cover                  *coverage
	done                   chan struct{}

	mu       sync.Mutex
	summary  proto.TestSummary
	tree     *tree
	stopped  bool
	modules  map[string]string // module path to its folder in the checkout
	coverage *proto.Coverage   // read once the run has ended, if it measured it
	lastSent time.Time
}

// reader reads a kind of test command's output into a run's tree, a line at
// a time, and what is left once the command has ended.
type reader interface {
	feed(t *tree, line string)
	end(t *tree)
}

// launch is how a run's tests are run: the program, its arguments, the
// reader of its output, and the separator of its tests' names.
type launch struct {
	kind, name string
	args       []string
	reader     reader
	sep        string
	cover      *coverage // if it measures coverage
	env        []string  // added to the host's environment
}

// Start runs a test run configuration as the person was shown it, or the
// tests picked from it.
func (r *Runner) Start(ctx context.Context, p proto.TestStartParams) (proto.TestStarted, error) {
	rc, err := r.d.Runs.Get(p.ProjectID, p.ID)
	if err != nil {
		return proto.TestStarted{}, err
	}
	if rc.Command != p.Command {
		return proto.TestStarted{}, api.Errorf(proto.CodeConflict, "%s has changed since it was shown; check the command and run it again", rc.Name)
	}
	parts, err := r.picksOfLatest(p.ProjectID, p.Only)
	if err != nil {
		return proto.TestStarted{}, err
	}
	dir, err := r.d.Resolve(p.CheckoutParams)
	if err != nil {
		return proto.TestStarted{}, err
	}
	at, err := r.d.Folder(dir, rc.Folder)
	if err != nil {
		return proto.TestStarted{}, err
	}
	coverDir := ""
	if p.Coverage {
		if coverDir, err = newCoverDir(); err != nil {
			return proto.TestStarted{}, api.Errorf(proto.CodeUnavailable, "could not make a folder for the coverage report: %s", err)
		}
	}
	l, err := launchOf(rc.Command, dir, at, p.Only, parts, coverDir)
	if err == nil {
		l.env, err = r.d.Runs.Environ(dir, rc)
	}
	if err != nil {
		removeCoverDir(coverDir)
		return proto.TestStarted{}, err
	}
	title := rc.Name
	if len(p.Only) == 1 && p.Only[0].Test != "" {
		title = p.Only[0].Test
	} else if len(p.Only) > 0 {
		title = rc.Name + ": failed tests"
	}
	started, err := r.start(p.CheckoutParams, dir, at, title, l, func(x *run) { x.config, x.folder = rc.ID, rc.Folder })
	if err == nil {
		action := "tests start"
		if p.Coverage {
			action = "tests start with coverage"
		}
		r.d.Record(ctx, action, title+": "+rc.Command)
	}
	return started, err
}

// testName is a top-level test function's name.
var testName = regexp.MustCompile(`^(Test|Fuzz|Example)[\p{L}\p{N}_]*$`)

// StartOne runs one test or subtest of the package in a folder of the checkout.
func (r *Runner) StartOne(ctx context.Context, p proto.TestStartOneParams) (proto.TestStarted, error) {
	if top, _, _ := strings.Cut(p.Test, "/"); !testName.MatchString(top) || len(p.Test) > 1000 {
		return proto.TestStarted{}, api.Errorf(proto.CodeInvalid, "name a test function, such as TestParse")
	}
	dir, err := r.d.Resolve(p.CheckoutParams)
	if err != nil {
		return proto.TestStarted{}, err
	}
	at, err := r.d.Folder(dir, p.Dir)
	if err != nil {
		return proto.TestStarted{}, err
	}
	l := goLaunch([]string{"test", "-json", ".", "-run", runPattern([]string{p.Test})})
	started, err := r.start(p.CheckoutParams, dir, at, p.Test, l, func(x *run) { x.oneDir, x.folder = p.Dir, p.Dir })
	if err == nil {
		r.d.Record(ctx, "tests start", p.Test+" in "+p.Dir)
	}
	return started, err
}

// start runs the tests, ending the project's last run; what tells the new
// run what it ran.
func (r *Runner) start(where proto.CheckoutParams, dir, at, title string, l launch, what func(*run)) (proto.TestStarted, error) {
	r.starting.Lock()
	defer r.starting.Unlock()
	r.stopProject(where.ProjectID)
	proc, err := r.d.Programs.Start(at, l.name, l.args, l.env)
	if err != nil {
		if l.cover != nil {
			removeCoverDir(l.cover.dir)
		}
		return proto.TestStarted{}, api.Errorf(proto.CodeUnavailable, "could not run %s: %s", l.name, err)
	}
	x := &run{
		dir: dir, proc: proc, started: r.now(), reader: l.reader, cover: l.cover, done: make(chan struct{}), tree: newTree(l.sep), modules: modules(dir, at),
		summary: proto.TestSummary{ProjectID: where.ProjectID, Run: id.New(8), State: proto.TestRunning, Title: title, Checkout: where.Checkout, Kind: l.kind},
	}
	what(x)
	r.mu.Lock()
	r.runs[where.ProjectID] = x
	r.mu.Unlock()
	r.tell(x, true)
	go r.follow(x)
	return proto.TestStarted{Run: x.summary.Run}, nil
}

// maxLine is the longest line of a test command's output read; a longer one is left out.
const maxLine = 1 << 20

// follow reads the run's output until the test command ends.
func (r *Runner) follow(x *run) {
	defer guard.Recover("following a test run")
	defer close(x.done)
	in := bufio.NewReaderSize(x.proc.Output(), maxLine)
	for {
		line, err := in.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = in.ReadSlice('\n')
			}
			line = []byte("[flockdeck: a line longer than 1 MiB was left out]")
		}
		if text := strings.TrimRight(string(line), "\r\n"); text != "" || err == nil {
			x.mu.Lock()
			x.reader.feed(x.tree, text)
			x.mu.Unlock()
			r.tell(x, false)
		}
		if err != nil {
			break
		}
	}
	code := x.proc.Wait()
	var cov proto.Coverage
	if x.cover != nil {
		cov = x.cover.read(x.cover.report, x)
		removeCoverDir(x.cover.dir)
	}
	x.mu.Lock()
	if x.cover != nil {
		x.coverage = &cov
	}
	x.reader.end(x.tree)
	x.tree.end()
	x.summary.State = proto.TestDone
	if x.stopped {
		x.summary.State = proto.TestStopped
	}
	x.summary.ExitCode = &code
	entry := entryOf(x, r.now())
	x.mu.Unlock()
	r.remember(entry.Summary.ProjectID, entry)
	r.tell(x, true)
}

// tell broadcasts the run's summary, at most once in r.every unless now.
func (r *Runner) tell(x *run, now bool) {
	x.mu.Lock()
	if !now && time.Since(x.lastSent) < r.every {
		x.mu.Unlock()
		return
	}
	x.lastSent = time.Now()
	s := x.summary
	s.Counts = x.tree.counts()
	x.mu.Unlock()
	r.d.Broadcast("tests.changed", s)
}

// Stop ends a run of the project.
func (r *Runner) Stop(p proto.TestRunParams) error {
	x, err := r.run(p.ProjectID, p.Run)
	if err != nil {
		return err
	}
	r.end(x)
	return nil
}

func (r *Runner) end(x *run) {
	x.mu.Lock()
	x.stopped = true
	x.mu.Unlock()
	x.proc.Stop()
	<-x.done
}

func (r *Runner) stopProject(project string) {
	r.mu.Lock()
	x := r.runs[project]
	r.mu.Unlock()
	if x != nil {
		r.end(x)
	}
}

// Forget drops the latest run and the history of projects that are gone,
// those known says no to, ending a run still going first, so that it cannot
// add to the history after.
func (r *Runner) Forget(known func(project string) bool) {
	r.starting.Lock()
	defer r.starting.Unlock()
	r.mu.Lock()
	gone := map[string]*run{}
	for p, x := range r.runs {
		if !known(p) {
			gone[p] = x
		}
	}
	r.mu.Unlock()
	for _, x := range gone {
		r.end(x)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for p, x := range gone {
		if r.runs[p] == x {
			delete(r.runs, p)
		}
	}
	maps.DeleteFunc(r.history, func(p string, _ []proto.TestHistoryEntry) bool { return !known(p) })
}

// Close ends every run.
func (r *Runner) Close() {
	r.starting.Lock()
	defer r.starting.Unlock()
	r.mu.Lock()
	var runs []*run
	for _, x := range r.runs {
		runs = append(runs, x)
	}
	r.mu.Unlock()
	for _, x := range runs {
		r.end(x)
	}
}

func (r *Runner) run(project, runID string) (*run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	x := r.runs[project]
	if x == nil || x.summary.Run != runID {
		return nil, api.Errorf(proto.CodeNotFound, "that test run is gone")
	}
	return x, nil
}

// picksOfLatest refuses a pick whose package the project's latest run did
// not list, so a rerun runs only what that run did. It gives each pick's
// name in parts, where the run listed that test.
func (r *Runner) picksOfLatest(project string, only []proto.TestPick) ([][]string, error) {
	if len(only) == 0 {
		return nil, nil
	}
	r.mu.Lock()
	x := r.runs[project]
	r.mu.Unlock()
	parts := make([][]string, len(only))
	listed := map[string]bool{}
	for i, p := range only {
		if p.Name == nil {
			continue
		}
		if !nameOK(p.Name) {
			return nil, api.Errorf(proto.CodeInvalid, "a test's name is 1 to %d parts, none of them empty", proto.MaxTestNameParts)
		}
		parts[i] = p.Name
	}
	if x != nil {
		x.mu.Lock()
		for _, n := range x.tree.nodes {
			listed[n.Package] = true
		}
		for i, p := range only {
			if n := x.tree.lookup(p.Package, p.Test); n != nil && parts[i] == nil {
				parts[i] = n.parts
			}
		}
		x.mu.Unlock()
	}
	for _, p := range only {
		if p.Name == nil && !listed[p.Package] {
			return nil, api.Errorf(proto.CodeInvalid, "pick a package and a test of this run")
		}
	}
	return parts, nil
}

// nameOK says whether a test's name in parts, from the editor, is one a
// pattern can be made of.
func nameOK(name []string) bool {
	if len(name) == 0 || len(name) > proto.MaxTestNameParts {
		return false
	}
	for _, n := range name {
		if n == "" || len(n) > 1000 {
			return false
		}
	}
	return true
}

// Status is the project's latest run, in full.
func (r *Runner) Status(project string) proto.TestTree {
	r.mu.Lock()
	x := r.runs[project]
	r.mu.Unlock()
	if x == nil {
		return proto.TestTree{Summary: proto.TestSummary{ProjectID: project}, Nodes: []proto.TestNode{}}
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	s := x.summary
	s.Counts = x.tree.counts()
	out := proto.TestTree{Summary: s, Nodes: x.tree.listed(), Cut: x.tree.full, Dirs: map[string]string{}, Config: x.config, Dir: x.oneDir, Folder: x.folder, Coverage: x.cover != nil}
	for _, n := range x.tree.nodes {
		if n.Test == "" {
			if d, ok := folderOf(x.modules, n.Package); ok {
				out.Dirs[n.Package] = d
			}
		}
	}
	return out
}

// Coverage is what a run that measured coverage covered, once it has ended.
func (r *Runner) Coverage(p proto.TestRunParams) (proto.Coverage, error) {
	x, err := r.run(p.ProjectID, p.Run)
	if err != nil {
		return proto.Coverage{}, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	switch {
	case x.cover == nil:
		return proto.Coverage{}, api.Errorf(proto.CodeNotFound, "that run did not measure coverage")
	case x.coverage == nil:
		return proto.Coverage{}, api.Errorf(proto.CodeUnavailable, "the coverage is ready once the run ends")
	}
	return *x.coverage, nil
}

// removeCoverDir removes a run's coverage folder, if it has one.
func removeCoverDir(dir string) {
	if dir != "" {
		os.RemoveAll(dir)
	}
}

// Output is the end of a node's output.
func (r *Runner) Output(p proto.TestOutputParams) (proto.TestOutput, error) {
	x, err := r.run(p.ProjectID, p.Run)
	if err != nil {
		return proto.TestOutput{}, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	out, ok := x.tree.outputOf(p.Node)
	if !ok {
		return out, api.Errorf(proto.CodeNotFound, "that test is not in the run")
	}
	return out, nil
}

// importPath is a package path as go test takes it from a pick: never a flag.
var importPath = regexp.MustCompile(`^[\p{L}\p{N}_.~+/-]+$`)

// testArgs is go test's arguments for a command, with -json, and if tests are
// picked, their packages and a -run that matches them alone.
func testArgs(c gocmd.Command, only []proto.TestPick) ([]string, error) {
	args := append([]string{"test", "-json"}, c.BuildFlags...)
	if len(only) == 0 {
		return append(append(args, c.Packages...), c.Args...), nil
	}
	if len(only) > proto.MaxTestPicks {
		return nil, api.Errorf(proto.CodeTooLarge, "rerun at most %d tests at once", proto.MaxTestPicks)
	}
	var pkgs, tests []string
	whole := false
	for _, p := range only {
		if !importPath.MatchString(p.Package) || strings.HasPrefix(p.Package, "-") || len(p.Test) > 1000 || p.Name != nil {
			return nil, api.Errorf(proto.CodeInvalid, "pick a package and a test of this run")
		}
		if !slices.Contains(pkgs, p.Package) {
			pkgs = append(pkgs, p.Package)
		}
		whole = whole || p.Test == ""
		tests = append(tests, p.Test)
	}
	args = append(args, pkgs...)
	// The command's own -run and -skip would choose other tests.
	binary, rest := c.Args, []string(nil)
	if i := slices.Index(binary, "-args"); i >= 0 {
		binary, rest = binary[:i], binary[i:]
	}
	for i := 0; i < len(binary); i++ {
		name, _, hasValue := strings.Cut(binary[i], "=")
		if name == "-test.run" || name == "-test.skip" {
			if !hasValue {
				i++
			}
			continue
		}
		args = append(args, binary[i])
	}
	if !whole {
		args = append(args, "-run", runPattern(tests))
	}
	return append(args, rest...), nil
}

// runPattern matches the tests named: one, down to its subtest, or several
// by their top-level test.
func runPattern(tests []string) string {
	if len(tests) == 1 {
		parts := strings.Split(tests[0], "/")
		for i, p := range parts {
			parts[i] = "^" + regexp.QuoteMeta(p) + "$"
		}
		return strings.Join(parts, "/")
	}
	var tops []string
	for _, t := range tests {
		top, _, _ := strings.Cut(t, "/")
		if q := regexp.QuoteMeta(top); !slices.Contains(tops, q) {
			tops = append(tops, q)
		}
	}
	return "^(" + strings.Join(tops, "|") + ")$"
}

// modules finds the Go modules a run can name packages of: the one whose
// go.mod is at or above the folder it runs in, within the checkout. It maps
// each module path to its folder, relative to the checkout.
func modules(checkout, at string) map[string]string {
	out := map[string]string{}
	for dir := at; ; dir = filepath.Dir(dir) {
		rel, err := filepath.Rel(checkout, dir)
		if err != nil || strings.HasPrefix(rel, "..") {
			return out
		}
		if b, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			if m := modulePath(string(b)); m != "" {
				out[m] = filepath.ToSlash(rel)
			}
			return out
		}
		if dir == checkout {
			return out
		}
	}
}

func modulePath(gomod string) string {
	for _, line := range strings.Split(gomod, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return ""
}

// folderOf is a package's folder relative to the checkout, if a module of
// the run holds it.
func folderOf(mods map[string]string, pkg string) (string, bool) {
	for m, dir := range mods {
		rest, ok := strings.CutPrefix(pkg, m)
		if !ok || (rest != "" && rest[0] != '/') {
			continue
		}
		return strings.TrimPrefix(filepath.ToSlash(filepath.Join(dir, rest)), "./"), true
	}
	return "", false
}
