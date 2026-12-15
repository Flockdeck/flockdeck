package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// What git add -A stages into a snapshot: nested repositories left out,
// and what changes between listing the folders and adding them.

// nestedRepos makes n untracked folders holding a repository with no commits and n
// holding one with a commit, in dir.
func nestedRepos(t *testing.T, dir string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		gitRun(t, dir, "init", "-q", "--initial-branch=main", fmt.Sprintf("empty-%d", i))
		with := filepath.Join(dir, fmt.Sprintf("committed-%d", i))
		if err := os.MkdirAll(with, 0o700); err != nil {
			t.Fatal(err)
		}
		gitRun(t, with, "init", "-q", "--initial-branch=main")
		write(t, with, "x.txt", "x\n")
		gitRun(t, with, "add", "-A")
		gitRun(t, with, "commit", "-q", "-m", "inside")
	}
}

// Any number of untracked repositories, with commits and without, are left out, and
// the checkout's own changes are all that is compared.
func TestManyNestedRepositoriesAreLeftOutAndTheRestIsStaged(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	nestedRepos(t, wt["wa"], 7)
	editLine(t, wt["wa"], "a.txt", 4, "edited")
	write(t, wt["wa"], "new.txt", "new\n")
	snap, _, err := snapOf(t, repo, wt["wa"], true)
	if err != nil {
		t.Fatal(err)
	}
	if got := sortedPaths(snap.Paths); got != "a.txt,new.txt" {
		t.Errorf("paths = %s, want a.txt and new.txt", got)
	}
}

// makeUnreadable takes the right to read path away from everybody, including the
// test, and gives it back when the test ends. It skips the test when that cannot be
// done here.
func makeUnreadable(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("icacls", path, "/deny", "*S-1-1-0:(R)").CombinedOutput(); err != nil {
			t.Skipf("cannot deny read: %v %s", err, out)
		}
		t.Cleanup(func() { _ = exec.Command("icacls", path, "/remove:d", "*S-1-1-0").Run() })
	} else {
		if err := os.Chmod(path, 0); err != nil {
			t.Skipf("cannot deny read: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	}
	if f, err := os.Open(path); err == nil {
		f.Close()
		t.Skip("the file is still readable (running as an administrator or root?)")
	}
}

// A file git cannot read, among more nested repositories than git's error message
// keeps lines of, fails the snapshot: the real error comes after the lines kept, and
// the snapshot must not go on without the file because it was cut off.
func TestAnUnreadableFileAmongManyNestedRepositoriesFailsTheSnapshot(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"with commits", "empty", "both"} {
		repo, wt := radarRepo(t, "wa")
		dir := wt["wa"]
		switch which {
		case "both":
			nestedRepos(t, dir, 7)
		case "empty":
			for i := 0; i < 8; i++ {
				gitRun(t, dir, "init", "-q", "--initial-branch=main", fmt.Sprintf("empty-%d", i))
			}
		case "with commits":
			nestedRepos(t, dir, 7)
			for i := 0; i < 7; i++ {
				_ = os.RemoveAll(filepath.Join(dir, fmt.Sprintf("empty-%d", i)))
			}
		}
		write(t, dir, "secret.txt", "cannot be read\n")
		makeUnreadable(t, filepath.Join(dir, "secret.txt"))
		editLine(t, dir, "a.txt", 4, "edited")
		snap, _, err := snapOf(t, repo, dir, true)
		if err == nil {
			t.Errorf("%s: the snapshot succeeded with paths %v, leaving out a file git could not read", which, snap.Paths)
			continue
		}
		if !strings.Contains(err.Error(), "secret.txt") && !strings.Contains(strings.ToLower(err.Error()), "permission denied") {
			t.Errorf("%s: the error does not say what went wrong: %v", which, err)
		}
	}
}

func dir2len(d string) int { return len(d) }

// Whatever happens to a path, a snapshot either has it or is an error: never a
// snapshot that quietly lacks a file. Here a path longer than Windows allows by
// default; where it cannot be made, or git adds it, nothing is wrong either way.
func TestAPathGitCannotAddIsNeverQuietlyLeftOut(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	long := dir
	for len(long) < dir2len(dir)+300 {
		long = filepath.Join(long, strings.Repeat("d", 40))
	}
	mk := long
	if err := os.MkdirAll(mk, 0o700); err != nil {
		t.Skipf("cannot make a path that long: %v", err)
	}
	if err := os.WriteFile(filepath.Join(mk, "deep.txt"), []byte("deep\n"), 0o600); err != nil {
		t.Skipf("cannot write in a path that long: %v", err)
	}
	snap, _, err := snapOf(t, repo, dir, true)
	if err != nil {
		if runtime.GOOS == "windows" {
			// core.longpaths is set on the scratch commands, so a long path is staged.
			t.Fatalf("a path past MAX_PATH was refused although core.longpaths is on: %v", err)
		}
		return // refused loudly: fine
	}
	found := false
	for _, p := range snap.Paths {
		found = found || strings.HasSuffix(p, "deep.txt")
	}
	if !found {
		t.Errorf("the snapshot succeeded without the deep file: %v", snap.Paths)
	}
}

func onceBeforeAdd(t *testing.T, f func()) {
	t.Helper()
	old := beforeAdd
	t.Cleanup(func() { beforeAdd = old })
	done := false
	beforeAdd = func() {
		if !done {
			done = true
			f()
		}
	}
}

// A nested repository and a file that are gone by the time git add runs do not
// fail the snapshot: git add -A has nothing to say about what is not there.
func TestAPathDeletedBetweenListingAndAddingIsNotAnError(t *testing.T) {
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	nestedRepos(t, dir, 2)
	write(t, dir, "vanishing.txt", "gone soon\n")
	editLine(t, dir, "a.txt", 4, "edited")
	old := beforeAdd
	t.Cleanup(func() { beforeAdd = old })
	beforeAdd = func() {
		_ = os.RemoveAll(filepath.Join(dir, "empty-0"))
		_ = os.RemoveAll(filepath.Join(dir, "committed-1"))
		_ = os.Remove(filepath.Join(dir, "vanishing.txt"))
	}
	snap, _, err := snapOf(t, repo, dir, true)
	if err != nil {
		t.Fatalf("snapshot with paths deleted in the gap: %v", err)
	}
	if got := sortedPaths(snap.Paths); got != "a.txt" {
		t.Errorf("paths = %s, want a.txt", got)
	}
}

// A repository with no commit that appears between the listing and the add makes
// git refuse the whole add: the listing is done again and the snapshot is made.
func TestANoCommitRepositoryThatAppearsInTheGapIsRetried(t *testing.T) {
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	editLine(t, dir, "a.txt", 4, "edited")
	onceBeforeAdd(t, func() { gitRun(t, dir, "init", "-q", "--initial-branch=main", "late") })
	snap, s, err := snapOf(t, repo, dir, true)
	if err != nil {
		t.Fatalf("snapshot with an empty repository made in the gap: %v", err)
	}
	if got := sortedPaths(snap.Paths); got != "a.txt" {
		t.Errorf("paths = %s, want a.txt", got)
	}
	if tree := snapTree(t, s, dir, snap); strings.Contains(tree, "late") {
		t.Errorf("the tree holds the late repository: %s", tree)
	}
}

// One with a commit is staged by git as a gitlink, and said so in a warning: it is
// taken out again.
func TestACommittedRepositoryThatAppearsInTheGapIsNotStaged(t *testing.T) {
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	editLine(t, dir, "a.txt", 4, "edited")
	onceBeforeAdd(t, func() { committedRepoAt(t, filepath.Join(dir, "late")) })
	snap, s, err := snapOf(t, repo, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := sortedPaths(snap.Paths); got != "a.txt" {
		t.Errorf("paths = %s, want a.txt", got)
	}
	if tree := snapTree(t, s, dir, snap); strings.Contains(tree, "late") || strings.Contains(tree, "160000") {
		t.Errorf("the tree holds the late repository: %s", tree)
	}
}

// A user whose git warns of every file (core.autocrlf=true says so for each file with
// LF line endings) has the reason for a failure pushed out of the lines an error keeps.
// The retry for a repository with no commit that appeared in the gap does not depend
// on those lines: it is decided by listing the folders again.
func TestANoCommitRepositoryInTheGapIsRetriedWhenGitWarnsOfEveryFile(t *testing.T) {
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	gitRun(t, dir, "config", "core.autocrlf", "true")
	for i := 0; i < 8; i++ {
		write(t, dir, fmt.Sprintf("lf%d.txt", i), "one\ntwo\n")
	}
	onceBeforeAdd(t, func() { gitRun(t, dir, "init", "-q", "--initial-branch=main", "late") })
	snap, s, err := snapOf(t, repo, dir, true)
	if err != nil {
		t.Fatalf("snapshot with 8 warning files and a repository made in the gap: %v", err)
	}
	if len(snap.Paths) != 8 {
		t.Errorf("paths = %v, want the 8 files", snap.Paths)
	}
	if tree := snapTree(t, s, dir, snap); strings.Contains(tree, "late") {
		t.Errorf("the tree holds the late repository: %s", tree)
	}
}

// What git says is not read: a git that says it in another language, or says
// something else, fails the add the same way and the retry is the same. The first add
// is failed by a stand-in with a message in German.
func TestTheRetryDoesNotDependOnWhatGitSays(t *testing.T) {
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	editLine(t, dir, "a.txt", 4, "edited")
	onceBeforeAdd(t, func() { gitRun(t, dir, "init", "-q", "--initial-branch=main", "late") })
	var adds int
	withHook(t, func(ctx context.Context, args []string) error {
		if len(args) > 0 && args[0] == "add" {
			adds++
			if adds == 1 {
				return errors.New("fatal: 'late/' hat keinen ausgecheckten Commit")
			}
		}
		return nil
	})
	snap, _, err := snapOf(t, repo, dir, true)
	if err != nil {
		t.Fatalf("the retry did not happen for a message in German: %v", err)
	}
	if adds != 2 || sortedPaths(snap.Paths) != "a.txt" {
		t.Errorf("%d adds, paths %v, want a retry and a.txt", adds, snap.Paths)
	}

	// A failure that is not a repository that appeared stands, and is not retried.
	adds = 0
	withHook(t, func(ctx context.Context, args []string) error {
		if len(args) > 0 && args[0] == "add" {
			adds++
			return errors.New("fatal: eine ganz andere Sache")
		}
		return nil
	})
	if _, _, err := snapOf(t, repo, dir, true); err == nil || adds != 1 {
		t.Errorf("an add that failed for another reason: %v after %d adds, want the failure after one", err, adds)
	}
}

// The snapshot's own error for a failed add says why it failed, with the warnings git
// printed first left out.
func TestAFailedAddIsReportedWithoutTheWarningsBeforeIt(t *testing.T) {
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	editLine(t, dir, "a.txt", 4, "edited")
	var said strings.Builder
	for i := 0; i < 9; i++ {
		fmt.Fprintf(&said, "warning: LF will be replaced by CRLF in f%d.txt\n", i)
	}
	said.WriteString("fatal: unable to index file 'big.bin'")
	withHook(t, func(ctx context.Context, args []string) error {
		if len(args) > 0 && args[0] == "add" {
			return errors.New(said.String())
		}
		return nil
	})
	_, _, err := snapOf(t, repo, dir, true)
	if err == nil || !strings.Contains(err.Error(), "unable to index file") || strings.Contains(err.Error(), "warning:") {
		t.Errorf("the add's failure is %v, want the fatal line without the warnings", err)
	}
}

// A user's GIT_LITERAL_PATHSPECS=1 would stop ":(exclude)" being understood, and
// the nested repositories would be staged or the add would fail.
func TestUsersPathspecVariablesDoNotChangeTheSnapshot(t *testing.T) {
	for _, v := range []string{"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS"} {
		t.Run(v, func(t *testing.T) {
			repo, wt := radarRepo(t, "wa")
			dir := wt["wa"]
			nestedRepos(t, dir, 2)
			editLine(t, dir, "a.txt", 4, "edited")
			t.Setenv(v, "1")
			snap, _, err := snapOf(t, repo, dir, true)
			if err != nil {
				t.Fatalf("%s=1: %v", v, err)
			}
			if got := sortedPaths(snap.Paths); got != "a.txt" {
				t.Errorf("%s=1: paths = %s, want a.txt", v, got)
			}
		})
	}
}

// A clean filter that needs the user's locale (here: LC_ALL as the user has it, which
// is UTF-8) still runs under git add -A in the scratch commands.
func TestACleanFilterSeesTheUsersLocale(t *testing.T) {
	t.Setenv("LC_ALL", "C.UTF-8")
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	write(t, dir, "filter.sh", "case \"$LC_ALL\" in *UTF-8*) cat;; *) echo \"locale is $LC_ALL\" >&2; exit 1;; esac\n")
	write(t, dir, ".gitattributes", "*.loc filter=loc\n")
	// The filter is in a global configuration of the test's: one in the checkout's own is
	// refused.
	withGlobalFilter(t, "loc", "clean = sh ./filter.sh", "required = true")
	write(t, dir, "x.loc", "content\n")
	editLine(t, dir, "a.txt", 4, "edited")
	snap, _, err := snapOf(t, repo, dir, true)
	if err != nil {
		t.Fatalf("the clean filter did not get the user's locale: %v", err)
	}
	found := false
	for _, p := range snap.Paths {
		found = found || p == "x.loc"
	}
	if !found {
		t.Errorf("x.loc is not in the paths: %v", snap.Paths)
	}
}

// The scratch commands have their messages in one language and never ask for a
// terminal, and leave the rest of the locale to the user.
func TestTheScratchEnvironmentPinsOnlyTheMessages(t *testing.T) {
	t.Parallel()
	repo, _ := radarRepo(t, "wa")
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	have := map[string]bool{}
	for _, kv := range s.env {
		have[kv] = true
	}
	for _, kv := range []string{"LANGUAGE=C", "LC_MESSAGES=C", "GIT_TERMINAL_PROMPT=0"} {
		if !have[kv] {
			t.Errorf("the scratch environment lacks %s", kv)
		}
	}
	for kv := range have {
		if strings.HasPrefix(kv, "LC_ALL=") || strings.HasPrefix(kv, "LC_CTYPE=") || strings.HasPrefix(kv, "LANG=") {
			t.Errorf("the scratch environment sets %s, which a clean filter may need as the user has it", kv)
		}
	}
}

// The user's own GIT_CONFIG_COUNT is kept: ours are numbered after theirs.
func TestScratchConfigDoesNotReplaceTheUsersOwn(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "2")
	s, err := NewScratch(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	env := strings.Join(s.env, "\n")
	for _, want := range []string{"GIT_CONFIG_COUNT=5", "GIT_CONFIG_KEY_2=", "GIT_CONFIG_KEY_3=", "GIT_CONFIG_KEY_4="} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %s:\n%s", want, env)
		}
	}
	if strings.Contains(env, "GIT_CONFIG_KEY_0=") || strings.Contains(env, "GIT_CONFIG_KEY_1=") {
		t.Error("the scratch overwrote entries 0 or 1, which are the user's")
	}
}

// What the working tree changed comes from git status: a file changed, gone,
// unmerged or untracked, and a nested repository as its folder, but not a
// change staged and left alone since.
func TestWorkPathsAreTheWorkingTreesChanges(t *testing.T) {
	h := strings.Repeat("a", 40)
	status := strings.Join([]string{
		"1 .M N... 100644 100644 100644 " + h + " " + h + " d/changed file.go",
		"1 M. N... 100644 100644 100644 " + h + " " + h + " staged.go",
		"1 .D N... 100644 100644 000000 " + h + " " + h + " gone.go",
		"u UU N... 100644 100644 100644 100644 " + h + " " + h + " " + h + " both.go",
		"? new.txt",
		"? nested/",
		"",
	}, "\x00")
	want := []string{"d/changed file.go", "gone.go", "both.go", "new.txt", "nested/"}
	if got := workPaths(status); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
