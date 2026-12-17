package checks

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

var git = gittest.Run

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, message string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", message)
}

const two = `{"checks":[{"name":"says","command":"echo hello world"},{"name":"fails","command":"exit 3"}]}`

func repo(t *testing.T, file string) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	write(t, dir, File, file)
	commit(t, dir, "one")
	return dir
}

// fakeCheckout is a checkout whose commit the test sets, for the runner's
// rules. What git counts as a difference is tested against git.
type fakeCheckout struct {
	mu     sync.Mutex
	commit string
}

func (c *fakeCheckout) Head(context.Context, string) (string, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.commit, false, nil
}

func (c *fakeCheckout) set(commit string) {
	c.mu.Lock()
	c.commit = commit
	c.mu.Unlock()
}

// folder is a checkout holding the checks file, read through a fake.
func folder(t *testing.T, r *Runner, file string) (string, *fakeCheckout) {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, File, file)
	c := &fakeCheckout{commit: "one"}
	r.checkout = c
	return dir, c
}

// finished waits until no run of the checkout is going.
func finished(t *testing.T, r *Runner, dir string) proto.ChecksState {
	t.Helper()
	for range 600 {
		r.mu.Lock()
		busy := r.busy[dir]
		r.mu.Unlock()
		if !busy {
			s, err := r.Get(context.Background(), "p", dir)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("checks did not finish")
	return proto.ChecksState{}
}

func TestNothingRunsUntilTheFileIsAllowed(t *testing.T) {
	ctx := context.Background()
	state := t.TempDir()
	r, err := Open(state, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	dir, checkout := folder(t, r, two)
	s, err := r.Get(ctx, "p", dir)
	if err != nil || !s.Present || s.Allowed || len(s.Checks) != 2 {
		t.Fatalf("%+v %v", s, err)
	}
	if err := r.Run(ctx, "p", dir); err == nil {
		t.Fatal("ran before being allowed")
	}
	if err := r.Allow("p", dir, "other"); err == nil {
		t.Fatal("allowed a file that was not shown")
	}
	if err := r.Allow("p", dir, s.Hash); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx, "p", dir); err != nil {
		t.Fatal(err)
	}
	s = finished(t, r, dir)
	if len(s.Runs) != 2 || s.Runs[0].Exit != 0 || s.Runs[1].Exit != 3 || s.Runs[0].Running {
		t.Fatalf("%+v", s.Runs)
	}
	out, err := r.Output("p", s.Runs[0].LogFile)
	if err != nil || !strings.Contains(out.Text, "hello world") {
		t.Fatalf("%+v %v", out, err)
	}
	if _, err := r.Output("other", s.Runs[0].LogFile); err == nil {
		t.Fatal("another project read the output")
	}

	// The allowance and the results outlive the host.
	again, err := Open(state, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	again.checkout = checkout
	if got, _ := again.Get(ctx, "p", dir); !got.Allowed || len(got.Runs) != 2 {
		t.Fatalf("%+v", got)
	}

	// A new commit: the old results are not of it.
	checkout.set("two")
	if s, _ = r.Get(ctx, "p", dir); !s.Allowed || len(s.Runs) != 0 {
		t.Fatalf("old results count: %+v", s)
	}
	// A changed file asks again.
	write(t, dir, File, `{"checks":[{"name":"says","command":"echo other"}]}`)
	checkout.set("three")
	if s, _ = r.Get(ctx, "p", dir); s.Allowed {
		t.Fatal("a changed file kept its allowance")
	}
	if err := r.Run(ctx, "p", dir); err == nil {
		t.Fatal("ran a changed file")
	}
}

func TestResultsNeedACleanCheckout(t *testing.T) {
	ctx := context.Background()
	r, err := Open(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// The check itself changes a tracked file.
	dir := repo(t, `{"checks":[{"name":"edits","command":"echo changed> a.txt"}]}`)
	write(t, dir, "a.txt", "a")
	commit(t, dir, "two")
	s, _ := r.Get(ctx, "p", dir)
	if err := r.Allow("p", dir, s.Hash); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx, "p", dir); err != nil {
		t.Fatal(err)
	}
	s = finished(t, r, dir)
	if !s.Dirty || len(s.Runs) != 1 || s.Runs[0].Exit == 0 {
		t.Fatalf("a pass over a changed checkout counted: %+v", s)
	}
	if err := r.Run(ctx, "p", dir); err == nil {
		t.Fatal("ran on a dirty checkout")
	}
}

func TestHiddenCharactersAreRefused(t *testing.T) {
	r, err := Open(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{
		`{"checks":[{"name":"a","command":"echo\nrm"}]}`,
		`{"checks":[{"name":"a","command":"echo ‮x"}]}`,
		`{"checks":[{"name":"a","command":"x"},{"name":"a","command":"y"}]}`,
		`not json`,
	} {
		dir, _ := folder(t, r, file)
		s, err := r.Get(context.Background(), "p", dir)
		if err != nil || s.Problem == "" || len(s.Checks) != 0 {
			t.Errorf("%q gave %+v %v", file, s, err)
		}
	}
}

// gated is a branch of a project with checks, its checks allowed and run, and
// what the merge preview says then.
func gated(t *testing.T, checks string, wait func(r *Runner, side string)) (*Runner, string, string, proto.MergeState) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	main := repo(t, checks)
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "a.txt", "a")
	commit(t, side, "two")
	got, _ := r.Get(ctx, "p", side)
	if err := r.Allow("p", side, got.Hash); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx, "p", side); err != nil {
		t.Fatal(err)
	}
	wait(r, side)
	s, err := r.preview(ctx, "p", side, main, vcs.MergePreview)
	if err != nil {
		t.Fatal(err)
	}
	return r, main, side, s
}

// A check that failed, or is still running, keeps the branch out, and says
// which. The others that passed are counted.
func TestTheMergeGateHoldsBackAFailedOrRunningCheck(t *testing.T) {
	ctx := context.Background()
	r, main, side, s := gated(t, `{"checks":[{"name":"fine","command":"exit 0"},{"name":"bad","command":"exit 3"}]}`,
		func(r *Runner, side string) { finished(t, r, side) })
	if s.Blocked != "bad failed." || s.Passed != 1 {
		t.Errorf("after a failed check: blocked %q, %d passed", s.Blocked, s.Passed)
	}
	if _, err := r.Merge(ctx, "p", side, main, s.Commit, s.IntoCommit, false); err == nil {
		t.Error("merged with a failed check")
	}

	// The check runs until the test lets it end, by making release.flag in the
	// checkout. A timed one ended before the gate was read on a slow runner.
	slow := `until [ -e release.flag ]; do sleep 0.05; done`
	if runtime.GOOS == "windows" {
		slow = `for /l %i in (0,0,1) do @if exist release.flag (exit) else (ping -n 1 127.0.0.1 >nul)`
	}
	r, main, side, s = gated(t, `{"checks":[{"name":"slow","command":"`+slow+`"}]}`, func(*Runner, string) {})
	// Let go however the test ends, so the check does not outlive it.
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(side, "release.flag"), nil, 0o600) })
	if s.Blocked != "slow is still running." {
		t.Errorf("while a check runs: blocked %q", s.Blocked)
	}
	if _, err := r.Merge(ctx, "p", side, main, s.Commit, s.IntoCommit, false); err == nil {
		t.Error("merged while a check ran")
	}
	write(t, side, "release.flag", "")
	finished(t, r, side)
}

func TestTheMergeGate(t *testing.T) {
	ctx := context.Background()
	r, err := Open(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	main := repo(t, `{"checks":[{"name":"passes","command":"exit 0"}]}`)
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "a.txt", "a")
	commit(t, side, "two")
	s, err := r.preview(ctx, "p", side, main, vcs.MergePreview)
	if err != nil || s.Blocked == "" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := r.Merge(ctx, "p", side, main, s.Commit, s.IntoCommit, false); err == nil {
		t.Fatal("merged with nothing run")
	}
	got, _ := r.Get(ctx, "p", side)
	if err := r.Allow("p", side, got.Hash); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx, "p", side); err != nil {
		t.Fatal(err)
	}
	finished(t, r, side)
	if s, _ = r.preview(ctx, "p", side, main, vcs.MergePreview); s.Blocked != "" || s.Passed != 1 {
		t.Fatalf("%+v", s)
	}
	// A branch that drops the file does not get through.
	git(t, side, "rm", "-q", File)
	git(t, side, "commit", "-q", "-m", "drop")
	if s, _ = r.preview(ctx, "p", side, main, vcs.MergePreview); !strings.Contains(s.Blocked, "removes") {
		t.Fatalf("%+v", s)
	}
	// Back to the checked commit: it merges.
	git(t, side, "reset", "-q", "--hard", "HEAD~1")
	s, _ = r.preview(ctx, "p", side, main, vcs.MergePreview)
	cmd := exec.Command("git", "config", "user.name", "t")
	cmd.Dir = main
	_ = cmd.Run()
	git(t, main, "config", "user.email", "t@example.com")
	// Through the method, the history is told git runs in the checkout
	// merged into, and told again once the merge is in.
	srv := api.New(api.Options{})
	h := &mergeHistory{}
	// As the host's: the project folder by no path or its own, the worktree by its.
	RegisterMerge(srv, r, func(p proto.CheckoutParams) (string, error) {
		x, err := os.Stat(p.Checkout)
		y, _ := os.Stat(main)
		if p.Checkout != "" && (err != nil || !os.SameFile(x, y)) {
			return side, nil
		}
		return main, nil
	}, func(context.Context, string, string) {}, h)
	c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
	var res proto.MergeResult
	if e := c.Call("vcs.merge", proto.MergeParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p", Checkout: side}, Commit: s.Commit, IntoCommit: s.IntoCommit}, &res); e != nil || res.Commit == "" {
		t.Fatalf("%+v %v", res, e)
	}
	if h.dir != main || !h.merged {
		t.Errorf("history told of %q, merged when done: %v", h.dir, h.merged)
	}
}

type mergeHistory struct {
	dir    string
	merged bool
}

func (h *mergeHistory) Git(dir string, _ []string) func() {
	h.dir = dir
	return func() {
		_, err := os.Stat(filepath.Join(dir, "a.txt"))
		h.merged = err == nil
	}
}

func TestFilesOutsideTheCommitStopAPass(t *testing.T) {
	ctx := context.Background()
	r, err := Open(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := repo(t, two)
	write(t, dir, "conftest.py", "x")
	if s, _ := r.Get(ctx, "p", dir); !s.Dirty {
		t.Fatal("an untracked file did not count")
	}
	commit(t, dir, "two")
	// Nor does telling git to look away from a file hide a change to it.
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		git(t, dir, "update-index", flag, "conftest.py")
		write(t, dir, "conftest.py", flag)
		if s, _ := r.Get(ctx, "p", dir); !s.Dirty {
			t.Fatalf("a change to a file under %s did not count", flag)
		}
		git(t, dir, "update-index", "--no-"+flag[2:], "conftest.py")
		write(t, dir, "conftest.py", "x")
	}
}

// git quotes a name with characters outside ASCII unless told not to, and the
// quoted name is not a file: a skipped file named so still counts.
func TestSkippedFileWithAQuotedNameCounts(t *testing.T) {
	ctx := context.Background()
	r, err := Open(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := repo(t, two)
	const name = "conftëst.py"
	write(t, dir, name, "x")
	commit(t, dir, "two")
	git(t, dir, "update-index", "--skip-worktree", name)
	if s, _ := r.Get(ctx, "p", dir); !s.Dirty {
		t.Fatal("a skipped file with a quoted name did not count")
	}
}

// A damaged checks state is moved aside, kept, and the host starts with none.
func TestADamagedChecksFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	movedAside := statefiletest.Damage(t, filepath.Join(dir, "checks", "state.json"))
	r, err := Open(dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	movedAside()
}

// A watcher may read the checks, so reading the checkout runs nothing the
// repository's own config names: with a clean filter, git status would run it
// on a file whose stat data is stale. The read is refused instead.
func TestReadingTheCheckoutRunsNoCleanFilter(t *testing.T) {
	ctx := context.Background()
	r, err := Open(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := repo(t, two)
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	write(t, dir, ".gitattributes", "*.txt filter=x\n")
	write(t, dir, "a.txt", "one\n")
	commit(t, dir, "filter")
	git(t, dir, "config", "filter.x.clean", "echo ran >> '"+marker+"'; cat")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "a.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(marker)

	if _, err := r.Get(ctx, "p", dir); err == nil || !strings.Contains(err.Error(), "filter.x.clean") {
		t.Errorf("the read was not refused: %v", err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("reading the checkout ran its clean filter")
	}
}

// A project that is gone takes its allowance and its runs, with their logs,
// with it; the host kept them for every project it ever ran checks in.
func TestAForgottenProjectTakesItsRunsAndLogs(t *testing.T) {
	ctx := context.Background()
	state := t.TempDir()
	r, err := Open(state, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	dir, _ := folder(t, r, two)
	s, _ := r.Get(ctx, "p", dir)
	if err := r.Allow("p", dir, s.Hash); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx, "p", dir); err != nil {
		t.Fatal(err)
	}
	s = finished(t, r, dir)
	if err := r.Forget(func(id string) bool { return id == "p" }); err != nil {
		t.Fatal(err)
	}
	if again := finished(t, r, dir); len(again.Runs) != 2 || !again.Allowed {
		t.Fatalf("a project still kept lost its runs: %+v", again)
	}
	if err := r.Forget(func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if gone := finished(t, r, dir); len(gone.Runs) != 0 || gone.Allowed {
		t.Errorf("the project's runs or allowance were kept: %+v", gone)
	}
	if _, err := os.Stat(r.logPath(s.Runs[0].LogFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("its log is still there: %v", err)
	}
}

// The gate reads the merge's summary, and the merge goes on from it rather
// than asking git the same questions again: the summary counts the branch's
// commits once. gittest.Runs sets git's trace, so the test does not run in
// parallel.
func TestAMergeReadsItsSummaryOnce(t *testing.T) {
	r, main, side, s := gated(t, `{"checks":[{"name":"passes","command":"exit 0"}]}`,
		func(r *Runner, side string) { finished(t, r, side) })
	git(t, main, "config", "user.name", "t")
	git(t, main, "config", "user.email", "t@example.com")
	var res proto.MergeResult
	var err error
	counts := 0
	for _, run := range gittest.Runs(t, func() {
		res, err = r.Merge(context.Background(), "p", side, main, s.Commit, s.IntoCommit, false)
	}) {
		if strings.Contains(run, "rev-list") && strings.Contains(run, "--count") {
			counts++
		}
	}
	if err != nil || res.Commit == "" {
		t.Fatalf("%+v %v", res, err)
	}
	if counts != 1 {
		t.Errorf("the merge counted the branch's commits %d times, want once", counts)
	}
}

// A merge refused because something moved since the review says what moved:
// it said the branch had new commits when the branch it goes into had moved,
// or when another device had already merged it, and sent the person to
// review a branch that had not changed.
func TestAMergeRefusedSinceTheReviewSaysWhatMoved(t *testing.T) {
	ctx := context.Background()
	passes := `{"checks":[{"name":"passes","command":"exit 0"}]}`
	r, main, side, s := gated(t, passes, func(r *Runner, side string) { finished(t, r, side) })
	write(t, main, "b.txt", "b")
	commit(t, main, "elsewhere")
	if _, err := r.Merge(ctx, "p", side, main, s.Commit, s.IntoCommit, false); err == nil || !strings.Contains(err.Error(), s.Into+" has new commits since the review") {
		t.Errorf("into moved: %v", err)
	}

	r, main, side, s = gated(t, passes, func(r *Runner, side string) { finished(t, r, side) })
	git(t, main, "config", "user.name", "t")
	git(t, main, "config", "user.email", "t@example.com")
	git(t, main, "merge", "-q", "--no-ff", "--no-edit", "side")
	if _, err := r.Merge(ctx, "p", side, main, s.Commit, s.IntoCommit, false); err == nil || !strings.Contains(err.Error(), "already merged") {
		t.Errorf("merged elsewhere: %v", err)
	}
}
