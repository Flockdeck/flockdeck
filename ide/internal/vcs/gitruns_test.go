package vcs

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Changes reads a status for each repository of a folder of them. It used
// to start git nine times for each: once for the prefix, once for the
// configuration, once for the status and six times to look for an operation
// under way. The places git keeps an operation's marks are now asked with
// the prefix, and the configuration is asked again only once its files
// change.
func TestStatusStartsGitThreeTimes(t *testing.T) {
	work, _ := repos(t)
	warm(t, work)
	runs := gittest.Runs(t, func() { status(t, work) })
	if len(runs) > 3 {
		t.Fatalf("a status started git %d times:\n%s", len(runs), strings.Join(runs, "\n"))
	}
}

// Each git run costs about 40 ms on Windows, and a window opening a project
// waits on its status. The configuration check goes with the prefix, and the
// remotes, which a branch with no upstream is counted against, with the
// status, so a status waits on two runs in a row, not four. Each run here
// waits for its partner to start: run one after the other, they never meet.
func TestStatusRunsTheChecksAlongsideTheReads(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "switch", "-c", "fresh")
	meet := func(started, partner chan struct{}, what string) {
		close(started)
		select {
		case <-partner:
		case <-time.After(30 * time.Second):
			t.Errorf("%s ran on its own", what)
		}
	}
	prefix, config, st, remotes := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	g := statusRuns
	g.prefix = func(ctx context.Context, dir string) (string, []string, error) {
		meet(prefix, config, "the prefix")
		return statusRuns.prefix(ctx, dir)
	}
	g.config = func(ctx context.Context, dir string) error {
		meet(config, prefix, "the configuration check")
		return statusRuns.config(ctx, dir)
	}
	g.status = func(ctx context.Context, dir string) (string, error) {
		meet(st, remotes, "the status")
		return statusRuns.status(ctx, dir)
	}
	g.remotes = func(dir string) []string {
		meet(remotes, st, "the remotes")
		return statusRuns.remotes(dir)
	}
	res, err := statusWith(context.Background(), "p", work, g)
	if err != nil || res.Checkout.Branch != "fresh" || !res.Checkout.NewBranch {
		t.Fatalf("status %+v, %v", res.Checkout, err)
	}
}

// A branch with no upstream is counted against the remote's branch of its
// name, or every branch of the remote. Whether the remote has one was asked
// of git, a run of its own before the count; it is read from the refs.
func TestANewBranchIsCountedWithOneGitRun(t *testing.T) {
	work, _ := repos(t)
	git(t, work, "switch", "-c", "fresh")
	write(t, work, "a.txt", "two\n")
	git(t, work, "commit", "-am", "second")
	warm(t, work)
	for _, pushed := range []bool{false, true} {
		if pushed {
			// Pushed without -u: the remote has the branch, which is not its upstream.
			write(t, work, "a.txt", "three\n")
			git(t, work, "commit", "-am", "third")
			git(t, work, "push", "origin", "HEAD~1:refs/heads/fresh")
			git(t, work, "fetch", "origin")
		}
		var st proto.StatusResult
		runs := gittest.Runs(t, func() { st = status(t, work) })
		var counts int
		for _, r := range runs {
			if strings.Contains(r, "rev-list") {
				counts++
			}
			if strings.Contains(r, "--verify") {
				t.Errorf("pushed %v: asked git for the remote's branch: %s", pushed, r)
			}
		}
		if counts != 1 || !st.Checkout.NewBranch || st.Checkout.Ahead != 1 {
			t.Errorf("pushed %v: %d counts, new branch %v, %d ahead; want 1, true, 1:\n%s",
				pushed, counts, st.Checkout.NewBranch, st.Checkout.Ahead, strings.Join(runs, "\n"))
		}
	}
}

// Opening a folder of repositories tracks the branches of each. Where each
// keeps them was asked of git, once a repository, one after another; it is
// read from the .git folder each has, and is where git says it is.
func TestTrackingAFolderOfReposStartsNoGit(t *testing.T) {
	root := gittest.MultiRepo(t)
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
	var repos []proto.Repo
	if runs := gittest.Runs(t, func() { repos = w.Track("p", root) }); len(runs) != 0 {
		t.Fatalf("tracking started git %d times:\n%s", len(runs), strings.Join(runs, "\n"))
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range repos {
		want, err := gitx.CommonDir(filepath.Join(root, filepath.FromSlash(r.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if got := w.projects["p"].trees[r.Path]; got == nil || got.common != want {
			t.Errorf("%s: tracked %+v, git says %s", r.Path, got, want)
		}
	}
}

// A status is one control message, so one of more changes than it can hold
// says there are too many rather than failing to send.
func TestAStatusOfTooManyChangesSaysSo(t *testing.T) {
	work, _ := repos(t)
	g := statusRuns
	g.status = func(context.Context, string) (string, error) {
		var b strings.Builder
		for i := range maxChanges + 1 {
			fmt.Fprintf(&b, "? new%05d.txt\x00", i)
		}
		return b.String(), nil
	}
	_, err := statusWith(context.Background(), "p", work, g)
	var e *proto.Error
	if !errors.As(err, &e) || e.Code != proto.CodeTooLarge {
		t.Fatalf("got %v", err)
	}
}

// Each run of git costs about 130 ms on Windows, start to start, and the
// review reads a branch on every change while an agent works. These are the
// runs a branch with one commit takes, so that a question asked twice shows
// up here rather than as a slower review. Each checkout's configuration is
// asked about once, on its first check, and then kept while its files stay
// the same.
func TestTheMergeAsksGitEachQuestionOnce(t *testing.T) {
	main, side := branched(t)
	counted := func(f func() error) []string {
		t.Helper()
		var err error
		runs := gittest.Runs(t, func() { err = f() })
		if err != nil {
			t.Fatal(err)
		}
		return runs
	}
	for _, c := range []struct {
		name string
		want int
		f    func() error
	}{
		{"a branch's summary", 5, func() error { _, err := BranchSummary(ctx, side, main, 10); return err }},
		// The first check of each checkout asks git about its configuration.
		{"the merge preview", 14, func() error { _, err := MergePreview(ctx, side, main); return err }},
		// The configuration of both is kept from the preview.
		{"the merge summary", 8, func() error { _, err := MergeSummary(ctx, side, main); return err }},
	} {
		if runs := counted(c.f); len(runs) != c.want {
			t.Errorf("%s ran git %d times, want %d:\n%s", c.name, len(runs), c.want, strings.Join(runs, "\n"))
		}
	}
	s, err := MergeSummary(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	// The summary's runs, the second read of main's commit, the merge, the git
	// merge starts of its own (stash create; maintenance is off in the tests)
	// and the commit the merge made.
	runs := counted(func() error { _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); return err })
	if len(runs) != 12 {
		t.Errorf("the merge ran git %d times, want 12:\n%s", len(runs), strings.Join(runs, "\n"))
	}
}

// warm has the repository's configuration asked about once, after which it
// is kept until its files change.
func warm(t *testing.T, dir string) {
	t.Helper()
	if _, err := writesFiles(ctx, dir); err != nil {
		t.Fatal(err)
	}
}

// A command that writes the checkout asked git for the prefix, for the
// configuration, and again for an operation under way, before it started.
// The prefix and the operation are asked in one run, and the configuration
// while its files have not changed not at all.
func TestAWriteChecksWithOneGitRun(t *testing.T) {
	work, _ := repos(t)
	warm(t, work)
	runs := gittest.Runs(t, func() {
		if _, err := startsOperation(ctx, work); err != nil {
			t.Error(err)
		}
	})
	if len(runs) != 1 || !strings.HasPrefix(runs[0], "git rev-parse") {
		t.Errorf("the checks started git %d times, want one rev-parse:\n%s", len(runs), strings.Join(runs, "\n"))
	}
}

// A switch checks the files it writes from the repository's top, which it
// found from the prefix it asked for as it started, or remembered from an
// earlier call. It used to ask again.
func TestASwitchAsksForThePrefixOnce(t *testing.T) {
	work, _ := repos(t)
	warm(t, work)
	git(t, work, "branch", "other")
	runs := gittest.Runs(t, func() {
		if err := Switch(ctx, work, "other", false); err != nil {
			t.Error(err)
		}
	})
	asked := 0
	for _, r := range runs {
		if strings.Contains(r, "--show-prefix") {
			asked++
		}
	}
	if asked > 1 {
		t.Errorf("a switch asked for the prefix %d times:\n%s", asked, strings.Join(runs, "\n"))
	}
}

// The configuration is kept by what its files say, not for a time, so a
// setting added just after a check is refused by the next.
func TestASettingAddedBetweenChecksIsRefusedAtOnce(t *testing.T) {
	work, _ := repos(t)
	warm(t, work)
	git(t, work, "config", "merge.x.driver", "cat")
	if _, err := writesFiles(ctx, work); err == nil || !strings.Contains(err.Error(), "merge.x.driver") {
		t.Fatalf("a write after the setting was added: %v", err)
	}
	git(t, work, "config", "--unset", "merge.x.driver")
	if _, err := writesFiles(ctx, work); err != nil {
		t.Errorf("a write after the setting was taken away: %v", err)
	}
}

// The worktree list reads each tree's HEAD, and the forecast that follows it
// in the same request takes the commits from there. It used to ask git for
// the project folder's twice more and for each branch's once.
func TestTheForecastTakesTheHeadsFromTheList(t *testing.T) {
	main, _ := branched(t)
	k := newKept()
	t.Cleanup(func() {
		for c, r := range k.repos {
			k.drop(c, r)
		}
	})
	trees, read, err := worktreesKeyed(ctx, main, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	runs := gittest.Runs(t, func() {
		if _, _, err := k.forecast(ctx, main, trees, read); err != nil {
			t.Error(err)
		}
	})
	if slices.Contains(runs, "git rev-parse HEAD") {
		t.Errorf("the forecast asked git for a HEAD the list had read:\n%s", strings.Join(runs, "\n"))
	}
}

// The merge order lands a branch on the project's commit to see what that
// breaks for another branch touching the same files. With no such branch it
// made the merge and its commit anyway, on every worktree list.
func TestTheMergeOrderLandsABranchOnlyForAnother(t *testing.T) {
	main, _ := branched(t)
	trees, err := Worktrees(ctx, main, nil)
	if err != nil {
		t.Fatal(err)
	}
	runs := gittest.Runs(t, func() {
		if _, _, err := Forecast(ctx, main, trees); err != nil {
			t.Error(err)
		}
	})
	for _, r := range runs {
		if strings.Contains(r, "merge forecast") {
			t.Errorf("one branch was landed for none:\n%s", strings.Join(runs, "\n"))
		}
	}
}

// A landing in the merge order is the same commit while the two it merges
// stay the same, and the kept store still holds it, so the next worktree
// list takes it from there. It merged and committed each again every time.
func TestTheNextForecastTakesTheLandingsItMade(t *testing.T) {
	work, _ := repos(t)
	write(t, work, "shared.txt", "one\ntwo\n")
	commitAll(t, work, "base")
	for _, name := range []string{"alpha", "beta"} {
		p, err := NewWorktree(ctx, work, name)
		if err != nil {
			t.Fatal(err)
		}
		write(t, p, "shared.txt", name+"\ntwo\n")
		commitAll(t, p, name)
	}
	k := newKept()
	t.Cleanup(func() {
		for c, r := range k.repos {
			k.drop(c, r)
		}
	})
	forecast := func() ([]proto.MergeOrder, []string) {
		t.Helper()
		trees, read, err := worktreesKeyed(ctx, work, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		var order []proto.MergeOrder
		runs := gittest.Runs(t, func() { _, order, err = k.forecast(ctx, work, trees, read) })
		if err != nil {
			t.Fatal(err)
		}
		return order, runs
	}
	first, _ := forecast()
	again, runs := forecast()
	for _, r := range runs {
		if strings.Contains(r, "merge forecast") {
			t.Errorf("a landing was made again:\n%s", strings.Join(runs, "\n"))
		}
	}
	if len(again) != 2 || len(again[0].Breaks) != 1 || len(again[1].Breaks) != 1 || fmt.Sprint(again) != fmt.Sprint(first) {
		t.Errorf("the order was %+v, then %+v", first, again)
	}
}

// Each git run costs 50 to 100 ms on Windows. A new worktree asks where the
// repository's top and its shared git folder are with the check that it is
// one, and not again for its pending record. A removal reads the state of
// the tree it removes, and not of every other tree of the repository: each
// is a git status.
func TestAWorktreeIsMadeAndRemovedWithFewGitRuns(t *testing.T) {
	work, _ := repos(t)
	if _, err := NewWorktree(ctx, work, "first"); err != nil {
		t.Fatal(err)
	}
	var path string
	made := gittest.Runs(t, func() {
		var err error
		if path, err = NewWorktree(ctx, work, "second"); err != nil {
			t.Fatal(err)
		}
	})
	asked := func(runs []string, what string) (n int) {
		for _, r := range runs {
			if strings.Contains(r, what) {
				n++
			}
		}
		return n
	}
	if n := asked(made, "--git-common-dir"); n != 1 {
		t.Errorf("making a worktree asked for the shared git folder %d times, want once:\n%s", n, strings.Join(made, "\n"))
	}
	if n := asked(made, "--show-toplevel"); n > 2 {
		t.Errorf("making a worktree asked for the top %d times, want at most twice:\n%s", n, strings.Join(made, "\n"))
	}
	removed := gittest.Runs(t, func() {
		if _, _, err := RemoveWorktree(ctx, work, path, nil, false); err != nil {
			t.Fatal(err)
		}
	})
	// git worktree remove runs a status of its own, of the tree it removes.
	if n := asked(removed, " status --porcelain=v2"); n != 1 {
		t.Errorf("removing one of three trees read %d statuses, want 1:\n%s", n, strings.Join(removed, "\n"))
	}
	t.Logf("made with %d runs, removed with %d", len(made), len(removed))
}

// What a person does in a project already open starts git this many times;
// each start costs 50 to 100 ms on Windows. A diff reads the changes and
// not the branch's standing against a remote, the last commit gives its id
// with it, the forecast finds the repository's folder without git, and the
// branch checked out is the one the list marks.
func TestEachActionOnAnOpenProjectStartsGitThisOften(t *testing.T) {
	work, _ := repos(t)
	write(t, work, "a.txt", "two\n")
	tree := filepath.Join(filepath.Dir(work), "tree")
	git(t, work, "worktree", "add", "-q", "-b", "side", tree)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []struct {
		name string
		runs int
		do   func() error
	}{
		{"a status of a new branch in a worktree", 4, func() error { _, err := Status(ctx, "p", tree); return err }},
		{"the worktrees and their forecast", 5, func() error {
			trees, read, err := worktreesKeyed(ctx, work, nil, "")
			if err == nil {
				_, _, err = keptForecasts.forecast(ctx, work, trees, read)
			}
			return err
		}},
		{"a changed file's diff", 3, func() error { _, err := Diff(ctx, work, "a.txt", SinceCommit); return err }},
		{"a file's history", 2, func() error { _, err := Log(ctx, work, proto.LogParams{Path: "a.txt"}); return err }},
		{"the last commit", 2, func() error { _, err := LastCommitOf(ctx, work); return err }},
		{"the branches", 1, func() error { _, err := Branches(ctx, work); return err }},
		{"the refs", 6, func() error { _, err := Refs(ctx, work); return err }},
	} {
		must(a.do()) // what is kept from a first run, as on an open project
		var err error
		runs := gittest.Runs(t, func() { err = a.do() })
		must(err)
		if len(runs) != a.runs {
			t.Errorf("%s started git %d times, want %d:\n%s", a.name, len(runs), a.runs, strings.Join(runs, "\n"))
		}
	}
}
