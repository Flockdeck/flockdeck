package gitx

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDiffOfAGlobbyNameIsNotAPattern covers a file whose name contains the
// characters git reads as a pathspec pattern.
func TestDiffOfAGlobbyNameIsNotAPattern(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)

	// "a1.txt" is exactly what the pattern "a[1].txt" matches, so a bare
	// pathspec picks up the sibling and misses the file that was asked for.
	write(t, repo, "a1.txt", "one\n")
	write(t, repo, "a[1].txt", "bracket\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "two files")
	write(t, repo, "a1.txt", "one\nsibling edit\n")
	write(t, repo, "a[1].txt", "bracket\nthe edit under review\n")

	diff, err := Diff(repo, "a[1].txt")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !strings.Contains(diff, "+the edit under review") {
		t.Errorf("diff missing the file's own change:\n%s", diff)
	}
	if strings.Contains(diff, "sibling edit") || strings.Contains(diff, "a/a1.txt") {
		t.Errorf("diff of a[1].txt also showed a1.txt:\n%s", diff)
	}

	// The same pathspec decides whether a file counts as untracked, which is
	// what makes it render as one addition rather than as a diff.
	write(t, repo, "b[2].txt", "brand new\n")
	diff, err = Diff(repo, "b[2].txt")
	if err != nil {
		t.Fatalf("diff of untracked: %v", err)
	}
	if !strings.Contains(diff, "+brand new") {
		t.Errorf("untracked bracketed file did not render as an addition:\n%s", diff)
	}
}

// write puts a file in the repository, failing the test if it cannot.
func write(t testing.TB, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDiffCoversTrackedAndUntracked checks both paths the panel needs.
func TestDiffCoversTrackedAndUntracked(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)

	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hello\nextra line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := Diff(repo, "README.md")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !strings.Contains(diff, "+extra line") {
		t.Errorf("tracked diff missing the addition:\n%s", diff)
	}

	// An untracked file has no diff in git's eyes, so its contents are shown
	// as an addition instead of an empty panel.
	if err := os.WriteFile(filepath.Join(repo, "fresh.txt"), []byte("brand new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err = Diff(repo, "fresh.txt")
	if err != nil {
		t.Fatalf("diff untracked: %v", err)
	}
	if !strings.Contains(diff, "+brand new") {
		t.Errorf("untracked file not rendered as an addition:\n%s", diff)
	}
}

// TestDiffIgnoresTheUsersDiffConfig covers the settings that change what git
// prints, which the panel has no way to recognise once it arrives.
func TestDiffIgnoresTheUsersDiffConfig(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)

	// Every one of these is a setting somebody really keeps: colour through a
	// pager, an external diff tool, and prefixes other than "a/" and "b/".
	gitRun(t, repo, "config", "color.ui", "always")
	gitRun(t, repo, "config", "diff.mnemonicPrefix", "true")
	gitRun(t, repo, "config", "diff.external", "cmd-that-does-not-exist")

	write(t, repo, "README.md", "hello\na second line\n")

	diff, err := Diff(repo, "README.md")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if strings.ContainsRune(diff, 0x1b) {
		t.Errorf("diff carries ANSI escapes, which the panel renders as text:\n%q", diff)
	}
	if !strings.Contains(diff, "+a second line") {
		t.Errorf("added line is not marked as an addition:\n%s", diff)
	}
	if !strings.Contains(diff, "--- a/README.md") || !strings.Contains(diff, "+++ b/README.md") {
		t.Errorf("diff does not use the a/ and b/ prefixes:\n%s", diff)
	}
}

// TestUntrackedSymlinkIsShownAsTheLink covers a new symlink in a working tree.
//
// git records a symlink as the path it points at, so that is what a diff of
// one should show. Reading through it instead prints the contents of whatever
// is on the other end, which is not what was added and need not be inside the
// working tree at all: node_modules/.bin and a checked-out framework are both
// full of links leading elsewhere.
func TestUntrackedSymlinkIsShownAsTheLink(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	private := t.TempDir()
	write(t, private, "private.txt", "TOP SECRET\n")
	elsewhere := filepath.Join(private, "private.txt")
	if err := os.Symlink(elsewhere, filepath.Join(repo, "link")); err != nil {
		t.Skipf("symlinks cannot be created here: %v", err)
	}

	diff, err := Diff(repo, "link")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if strings.Contains(diff, "TOP SECRET") {
		t.Errorf("the diff followed the link and printed what it points at:\n%s", diff)
	}
	if !strings.Contains(diff, "private.txt") {
		t.Errorf("the diff does not show the link's target:\n%s", diff)
	}
}

// TestDiffOfARenameShowsTheRename covers clicking a file that moved.
//
// The panel lists a rename under its new name, and a diff limited to that name
// alone gives git nothing to pair it against: it answers with the whole file
// as a fresh addition, burying whatever actually changed in it.
func TestDiffOfARenameShowsTheRename(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	body := strings.Repeat("a settled line\n", 200)
	write(t, repo, "old.txt", body)
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "the file before it moved")

	gitRun(t, repo, "mv", "old.txt", "new.txt")
	write(t, repo, "new.txt", body+"the one line that changed\n")
	gitRun(t, repo, "add", "-A")

	diff, err := Diff(repo, "new.txt")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if strings.Contains(diff, "new file mode") {
		t.Errorf("the rename is shown as a brand new file:\n%.400s", diff)
	}
	if !strings.Contains(diff, "rename from old.txt") {
		t.Errorf("diff does not name what the file was called:\n%.400s", diff)
	}
	if !strings.Contains(diff, "+the one line that changed") {
		t.Errorf("diff does not show the change:\n%.400s", diff)
	}
	if added := strings.Count(diff, "\n+"); added > 5 {
		t.Errorf("%d added lines for a rename with one edit in it", added)
	}

	// A file that really is new still reads as one.
	write(t, repo, "fresh.txt", "brand new\n")
	gitRun(t, repo, "add", "fresh.txt")
	fresh, err := Diff(repo, "fresh.txt")
	if err != nil {
		t.Fatalf("diff of a new file: %v", err)
	}
	if !strings.Contains(fresh, "+brand new") {
		t.Errorf("a genuinely new file is no longer shown as added:\n%s", fresh)
	}
}

// TestDiffRefusesPathsOutsideTheTree covers a path arriving from the browser:
// it names a file in the working tree, or it is refused.
func TestDiffRefusesPathsOutsideTheTree(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)

	outside := filepath.Join(filepath.Dir(repo), "secret.txt")
	if err := os.WriteFile(outside, []byte("private\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(outside) })

	for _, p := range []string{
		"../secret.txt",
		"sub/../../secret.txt",
		outside,
		"/etc/passwd",
		"",
	} {
		if out, err := Diff(repo, p); err == nil {
			t.Errorf("Diff(%q) was allowed and returned %q", p, out)
		}
	}

	// A path that stays inside is still served, including through a "..".
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Diff(repo, "sub/../README.md"); err != nil {
		t.Errorf("a path that resolves inside the tree should be served: %v", err)
	}
}

// TestTruncateDiffCutsOnALineBoundary covers an enormous diff: a cut at an
// exact byte count leaves half a line, which the panel then colours as though
// it were whole, and can split a multi-byte character.
func TestTruncateDiffCutsOnALineBoundary(t *testing.T) {
	t.Parallel()
	// Lines wide enough that the cap lands in the middle of one.
	line := "+" + strings.Repeat("é", 300) + "\n"
	whole := strings.Repeat(line, (maxDiffBytes/len(line))+10)

	got := truncateDiff(whole, len(whole))
	body, marker, found := strings.Cut(got, "… truncated")
	if !found {
		t.Fatal("a diff over the cap should say it was truncated")
	}
	if !strings.HasSuffix(body, "\n") {
		t.Error("the kept part should end at a line boundary")
	}
	if !strings.Contains(marker, "more bytes") {
		t.Errorf("marker = %q, want it to say how much was dropped", marker)
	}
	for _, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if l != strings.TrimSuffix(line, "\n") {
			t.Fatalf("a line was cut in half: %d bytes", len(l))
		}
	}

	// Anything within the cap is passed through untouched.
	small := "--- a\n+++ b\n+one\n"
	if truncateDiff(small, len(small)) != small {
		t.Error("a small diff should not be altered")
	}
}

// TestUntrackedDiffHasNoPhantomLastLine pins the shape of the synthetic diff
// shown for a new file: the trailing newline ends the last line, it does not
// begin an empty one.
func TestUntrackedDiffHasNoPhantomLastLine(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)

	if err := os.WriteFile(filepath.Join(repo, "fresh.txt"), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := Diff(repo, "fresh.txt")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	var added int
	for _, line := range strings.Split(strings.TrimSuffix(diff, "\n"), "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			added++
		}
	}
	if added != 2 {
		t.Errorf("added lines = %d, want 2:\n%s", added, diff)
	}
	if !strings.Contains(diff, "@@ -0,0 +1,2 @@") {
		t.Errorf("expected a hunk header covering both lines:\n%s", diff)
	}

	// A file with no final newline is marked the way git marks it.
	if err := os.WriteFile(filepath.Join(repo, "bare.txt"), []byte("no newline"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err = Diff(repo, "bare.txt")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !strings.Contains(diff, `\ No newline at end of file`) {
		t.Errorf("missing the no-newline marker:\n%s", diff)
	}
}

// TestUpstreamOfAgreesWithStatus checks the cheap upstream lookup Push relies
// on against the one that walks the working tree to find out.
func TestUpstreamOfAgreesWithStatus(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}

	repo := newRepo(t)
	gitRun(t, repo, "remote", "add", "origin", origin)
	if got := UpstreamOf(repo); got != "" {
		t.Errorf("upstream = %q before anything is pushed, want none", got)
	}

	gitRun(t, repo, "push", "--set-upstream", "origin", "main")
	want := StatusOf(repo).Upstream
	if want == "" {
		t.Fatal("status reports no upstream after one was set")
	}
	if got := UpstreamOf(repo); got != want {
		t.Errorf("upstream = %q, want %q as status reports it", got, want)
	}

	// A branch with no upstream of its own must not borrow the one beside it.
	gitRun(t, repo, "checkout", "-b", "solo")
	if got := UpstreamOf(repo); got != "" {
		t.Errorf("upstream = %q on a branch that tracks nothing", got)
	}
}

// TestRemoteCommandsGetTheLongerDeadline checks that push, pull and fetch are
// not held to the deadline meant for reading the local repository, and that
// reading the local repository is not held to theirs.
func TestRemoteCommandsGetTheLongerDeadline(t *testing.T) {
	repo := newRepo(t)
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}
	gitRun(t, repo, "remote", "add", "origin", origin)
	// With an upstream, so that pull gets as far as asking the remote.
	gitRun(t, repo, "push", "-q", "-u", "origin", "main")

	if networkTimeout <= commandTimeout {
		t.Errorf("network deadline %s is no longer than the local one %s",
			networkTimeout, commandTimeout)
	}

	// Shortening it to nothing is how the deadline a command actually ran
	// under can be read back out of the message it fails with.
	restore := networkTimeout
	t.Cleanup(func() { networkTimeout = restore })
	networkTimeout = time.Nanosecond

	for _, tc := range []struct {
		name string
		run  func() (string, error)
	}{
		{"fetch", func() (string, error) { return Fetch(repo) }},
		{"pull", func() (string, error) { return Pull(repo, PullFastForward) }},
	} {
		_, err := tc.run()
		if err == nil {
			t.Errorf("%s: expected the shortened deadline to stop it", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), "gave up after 1ns") {
			t.Errorf("%s did not run under the network deadline: %v", tc.name, err)
		}
	}

	// Nothing local borrows it, or every pane header would stop working.
	if got := StatusOf(repo).Branch; got != "main" {
		t.Errorf("branch = %q; a status call should be unaffected", got)
	}
}

// gitRun runs a git command in dir and returns its output, failing the test on
// error.
func gitRun(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

// TestTruncatedUntrackedFileCountsWhatWasNeverRead is about the note a large
// new file's diff ends on. The lines left over were counted in the part that
// was read, so a file with a quarter of a million lines still to go was said
// to have a few tens of thousands.
func TestTruncatedUntrackedFileCountsWhatWasNeverRead(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	const size = 800_000
	if err := os.WriteFile(filepath.Join(repo, "short-lines.txt"), []byte(strings.Repeat("x\n", size/2)), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := Diff(repo, "short-lines.txt")
	if err != nil {
		t.Fatal(err)
	}
	var left int
	tail := diff[strings.LastIndex(strings.TrimSuffix(diff, "\n"), "\n")+1:]
	if _, err := fmt.Sscanf(tail, "… truncated, %d more bytes", &left); err != nil {
		t.Fatalf("diff ends %q, want what is left given in bytes", tail)
	}
	shown := strings.Count(diff, "\n+x")
	if want := size - 2*shown; left != want {
		t.Errorf("%d more bytes, want %d", left, want)
	}
}

// TestRemoteFailuresSayWhatToDoNext covers the three ways the panel's push and
// pull commonly fail. Each arrived as git's advice cut down to the lines that
// did not say what to do about it.
func TestRemoteFailuresSayWhatToDoNext(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}
	mine := newRepo(t)
	gitRun(t, mine, "remote", "add", "origin", origin)

	if _, err := Pull(mine, PullFastForward); err == nil || !strings.Contains(err.Error(), "push it first") {
		t.Errorf("pull with no upstream: %v", err)
	}
	gitRun(t, mine, "push", "-q", "-u", "origin", "main")

	// Someone else pushes, and this checkout commits without pulling.
	theirs := t.TempDir()
	cmd = exec.Command("git", "clone", "-q", origin, theirs)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("clone: %v: %s", err, out)
	}
	gitRun(t, theirs, "-c", "user.email=o@x", "-c", "user.name=o", "commit", "-q", "--allow-empty", "-m", "theirs")
	gitRun(t, theirs, "push", "-q")
	gitRun(t, mine, "commit", "-q", "--allow-empty", "-m", "mine")

	if _, err := Push(mine, PushOptions{}); err == nil || !strings.Contains(err.Error(), "Pull them in, then push again") {
		t.Errorf("rejected push: %v", err)
	}
	if _, err := Pull(mine, PullFastForward); err == nil || !strings.Contains(err.Error(), "merge or rebase") {
		t.Errorf("pull of diverged branches: %v", err)
	}
}

// TestDiffOfAFileBackAsItWasCommittedIsEmpty: with the working tree back to
// the last commit and the index not, the diff asked again for the index
// against the working tree, and showed an edit the commit would not contain.
func TestDiffOfAFileBackAsItWasCommittedIsEmpty(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	write(t, repo, "README.md", "hello\nstaged\n")
	gitRun(t, repo, "add", "README.md")
	write(t, repo, "README.md", "hello\n")
	diff, err := Diff(repo, "README.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(diff) != "" {
		t.Errorf("diff = %q, want nothing: the file is as the last commit has it", diff)
	}
}

// TestAFirstPushToATakenNameDoesNotSendTheReaderInACircle: the push said "pull
// them in", and the pull said "push it first". The pull had no upstream, since
// only a push that succeeds sets one.
func TestAFirstPushToATakenNameDoesNotSendTheReaderInACircle(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "-q", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}
	theirs := newRepo(t)
	gitRun(t, theirs, "remote", "add", "origin", origin)
	gitRun(t, theirs, "push", "-q", "origin", "main")
	gitRun(t, theirs, "checkout", "-q", "-b", "feature")
	gitRun(t, theirs, "commit", "-q", "--allow-empty", "-m", "their feature")
	gitRun(t, theirs, "push", "-q", "origin", "feature")

	mine := newRepo(t)
	gitRun(t, mine, "remote", "add", "origin", origin)
	gitRun(t, mine, "checkout", "-q", "-b", "feature")
	gitRun(t, mine, "commit", "-q", "--allow-empty", "-m", "my feature")
	_, err := Push(mine, PushOptions{})
	if err == nil || !strings.Contains(err.Error(), "already has a branch called feature") ||
		!strings.Contains(err.Error(), "git pull origin feature") {
		t.Errorf("first push to a taken name: %v", err)
	}
}

// TestPushWithNoRemoteToChooseSaysHow: the panel can neither add a remote nor
// pick one, and "push manually" left the reader to work out how.
func TestPushWithNoRemoteToChooseSaysHow(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	if _, err := Push(repo, PushOptions{}); err == nil || !strings.Contains(err.Error(), "git remote add origin") {
		t.Errorf("push with no remote: %v", err)
	}
	gitRun(t, repo, "remote", "add", "fork", t.TempDir())
	gitRun(t, repo, "remote", "add", "upstream", t.TempDir())
	if _, err := Push(repo, PushOptions{}); err == nil || !strings.Contains(err.Error(), "git push -u fork main") {
		t.Errorf("push with two remotes and no origin: %v", err)
	}
}

// TestPullWaitsOutAnotherGitsLock: bringing a branch up to date writes the
// index, and a pull that met an agent's own git holding it failed with git's
// fetch lines and a cut-off explanation of the lock.
func TestPullWaitsOutAnotherGitsLock(t *testing.T) {
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "-q", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}
	mine := newRepo(t)
	gitRun(t, mine, "remote", "add", "origin", origin)
	gitRun(t, mine, "push", "-q", "-u", "origin", "main")
	theirs := t.TempDir()
	cmd = exec.Command("git", "clone", "-q", origin, theirs)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("clone: %v: %s", err, out)
	}
	gitRun(t, theirs, "-c", "user.email=o@x", "-c", "user.name=o", "commit", "-q", "--allow-empty", "-m", "theirs")
	gitRun(t, theirs, "push", "-q")

	restore := lockWait
	t.Cleanup(func() { lockWait = restore })
	lockWait = 10 * time.Second
	lock := filepath.Join(mine, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The other git lets go once the pull has met its lock.
	afterLockedAttempt = func(int) { os.Remove(lock) }
	t.Cleanup(func() { afterLockedAttempt = nil })
	if _, err := Pull(mine, PullFastForward); err != nil {
		t.Fatalf("a lock let go of should be waited out: %v", err)
	}
	if st := StatusOf(mine); st.Behind != 0 {
		t.Errorf("behind = %d after the pull, want 0", st.Behind)
	}
}

// TestPushToAnUpstreamOfAnotherNameSaysHow: a branch tracking a remote branch
// of another name is refused by the default push.default, and git's account
// of it was cut off before the line saying what to do.
func TestPushToAnUpstreamOfAnotherNameSaysHow(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "-q", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}
	repo := newRepo(t)
	gitRun(t, repo, "config", "push.default", "simple")
	gitRun(t, repo, "remote", "add", "origin", origin)
	gitRun(t, repo, "push", "-q", "-u", "origin", "main")
	gitRun(t, repo, "checkout", "-q", "-b", "feature-x")
	gitRun(t, repo, "branch", "--set-upstream-to", "origin/main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "work")

	_, err := Push(repo, PushOptions{})
	if err == nil || !strings.Contains(err.Error(), "tracks origin/main") || !strings.Contains(err.Error(), "git push -u origin feature-x") {
		t.Errorf("err = %v, want it to name the upstream and the way out", err)
	}
}

// TestPushOfABranchTrackingALocalOneSaysSo: git's way out for a branch that
// tracks a local branch was "git push . HEAD:main", into the repository
// itself, cut off in the toast besides.
func TestPushOfABranchTrackingALocalOneSaysSo(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "-q", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}
	repo := newRepo(t)
	gitRun(t, repo, "config", "push.default", "simple")
	gitRun(t, repo, "remote", "add", "origin", origin)
	gitRun(t, repo, "push", "-q", "-u", "origin", "main")
	gitRun(t, repo, "checkout", "-q", "-b", "feature", "--track", "main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "work")

	_, err := Push(repo, PushOptions{})
	if err == nil || !strings.Contains(err.Error(), "tracks the local branch main") ||
		!strings.Contains(err.Error(), "git push -u origin feature") || strings.Contains(err.Error(), "git push .") {
		t.Errorf("err = %v, want it to say the upstream is local and give the way out", err)
	}
}

// TestFetchOnABranchTrackingALocalOneReachesTheRemote: the branch's remote is
// the repository itself, and a bare fetch brought down nothing while its
// output read like a fetch.
func TestFetchOnABranchTrackingALocalOneReachesTheRemote(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "-q", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}
	repo := newRepo(t)
	gitRun(t, repo, "remote", "add", "origin", origin)
	gitRun(t, repo, "push", "-q", "-u", "origin", "main")
	theirs := t.TempDir()
	cmd = exec.Command("git", "clone", "-q", origin, theirs)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("clone: %v: %s", err, out)
	}
	gitRun(t, theirs, "-c", "user.email=o@x", "-c", "user.name=o", "commit", "-q", "--allow-empty", "-m", "theirs")
	gitRun(t, theirs, "push", "-q")
	gitRun(t, repo, "checkout", "-q", "-b", "feature", "--track", "main")

	before := gitRun(t, repo, "rev-parse", "origin/main")
	if _, err := Fetch(repo); err != nil {
		t.Fatal(err)
	}
	if gitRun(t, repo, "rev-parse", "origin/main") == before {
		t.Error("origin/main did not move: the fetch never reached the remote")
	}
}

// TestAnotherFailureIsNotReportedAsTheLock: with a lock file in place, a
// failure that does not name it (a hook's rejection, no identity) was
// retried and then reported as another git command using the repository.
func TestAnotherFailureIsNotReportedAsTheLock(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	lock := filepath.Join(repo, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(lock) })

	other := &gitError{"Author identity unknown"}
	if got := indexLockOf(repo, other); got != "" {
		t.Errorf("indexLockOf = %q for a failure that is not the lock", got)
	}
	if got, held := waitForIndex(repo, other); got != "" || held {
		t.Errorf("waitForIndex = %q, %v for a failure that is not the lock", got, held)
	}
	named := &gitError{"fatal: Unable to create '" + lock + "': File exists."}
	if got := indexLockOf(repo, named); got == "" {
		t.Error("a failure naming the lock was not recognised")
	}
}

// A file the repository ignores (.env) is not a new file to show whole: the
// sealed phone reads Diff, and the desk's change list never offers it.
func TestDiffOfAnIgnoredFileDoesNotRenderIt(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("TOKEN=hunter2-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := Diff(repo, ".env")
	if err == nil && strings.Contains(diff, "hunter2-secret") {
		t.Errorf("an ignored file was shown:\n%s", diff)
	}
}

// TestDiffBeforeTheFirstCommit covers a project someone has just started:
// there is no HEAD to compare a staged file against, and git says so rather
// than treating it as empty.
func TestDiffBeforeTheFirstCommit(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo := t.TempDir()
	cmd := exec.Command("git", "init", "--initial-branch=main")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git init failed (%v): %s", err, out)
	}

	if err := os.WriteFile(filepath.Join(repo, "first.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", "first.txt")

	diff, err := Diff(repo, "first.txt")
	if err != nil {
		t.Fatalf("diff before the first commit: %v", err)
	}
	if !strings.Contains(diff, "+hello") {
		t.Errorf("staged file shows no addition:\n%s", diff)
	}
}

// TestDiffOfBinaryFileSaysSo covers dropping a screenshot into the tree: the
// panel renders whatever it is given as text, so the bytes must not be sent.
func TestDiffOfBinaryFileSaysSo(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)

	blob := []byte{0x89, 'P', 'N', 'G', 0x00, 0x1a, 0x0a, 0x00, 0xff, 0xfe}
	if err := os.WriteFile(filepath.Join(repo, "shot.png"), blob, 0o600); err != nil {
		t.Fatal(err)
	}

	diff, err := Diff(repo, "shot.png")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !strings.Contains(diff, "Binary file") {
		t.Errorf("diff = %q, want it to name the file as binary", diff)
	}
	if strings.ContainsRune(diff, 0) {
		t.Error("the raw bytes were sent to the interface")
	}
}

// TestDiffOfHugeUntrackedFileIsBounded covers a generated file dropped in the
// tree: only as much as the panel will show should be read, and the rest
// accounted for rather than silently dropped.
func TestDiffOfHugeUntrackedFileIsBounded(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)

	line := strings.Repeat("x", 99) + "\n"
	lines := (maxDiffBytes / len(line)) * 3
	if err := os.WriteFile(filepath.Join(repo, "generated.log"),
		[]byte(strings.Repeat(line, lines)), 0o600); err != nil {
		t.Fatal(err)
	}

	diff, err := Diff(repo, "generated.log")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if len(diff) > 2*maxDiffBytes {
		t.Errorf("diff is %d bytes, want it bounded near %d", len(diff), maxDiffBytes)
	}
	if !strings.Contains(diff, "truncated") {
		t.Error("a diff that stops early should say so")
	}
	if strings.HasSuffix(strings.TrimSuffix(diff, "\n"), "x") {
		t.Error("the diff should not end mid-line")
	}
}

// TestPushSetsUpstreamOnFirstPush is the case that otherwise makes a new
// worktree's branch need a hand-typed command.
func TestPushSetsUpstreamOnFirstPush(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	cmd := exec.Command("git", "init", "--bare", "--initial-branch=main")
	cmd.Dir = origin
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("bare init failed: %v: %s", err, out)
	}

	repo := newRepo(t)
	gitRun(t, repo, "remote", "add", "origin", origin)

	if got := StatusOf(repo).Upstream; got != "" {
		t.Fatalf("expected no upstream yet, got %q", got)
	}

	// git writes a push's summary to stderr, so a Push that returned stdout
	// alone left the interface with nothing to report but "done".
	out, err := Push(repo, PushOptions{})
	if err != nil {
		t.Fatalf("first push: %v", err)
	}
	if !strings.Contains(out, "main") {
		t.Errorf("push said %q, want git's own summary of the branch it pushed", out)
	}
	st := StatusOf(repo)
	if st.Upstream == "" {
		t.Error("the first push should set the upstream")
	}
	if st.Ahead != 0 {
		t.Errorf("ahead = %d after pushing, want 0", st.Ahead)
	}

	// A second push, now that an upstream exists, is a plain push.
	if err := os.WriteFile(filepath.Join(repo, "more.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "more")
	if StatusOf(repo).Ahead != 1 {
		t.Error("expected to be one commit ahead before pushing")
	}
	if _, err := Push(repo, PushOptions{}); err != nil {
		t.Fatalf("second push: %v", err)
	}
	if got := StatusOf(repo).Ahead; got != 0 {
		t.Errorf("ahead = %d after the second push, want 0", got)
	}
}

// A rewritten branch replaces the remote one only with a lease on the commit
// it was last fetched at, and a first push can leave the upstream unset.
func TestAForcePushNeedsALease(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	gitRun(t, origin, "init", "-q", "--bare", "--initial-branch=main")
	repo := newRepo(t)
	gitRun(t, repo, "remote", "add", "origin", origin)
	if _, err := Push(repo, PushOptions{NoUpstream: true}); err != nil {
		t.Fatal(err)
	}
	if got := StatusOf(repo).Upstream; got != "" {
		t.Fatalf("upstream %q, want none", got)
	}
	gitRun(t, repo, "branch", "-q", "--set-upstream-to=origin/main")
	pushed := strings.TrimSpace(gitRun(t, repo, "rev-parse", "HEAD"))
	gitRun(t, repo, "commit", "-q", "--amend", "-m", "amended")

	if _, err := Push(repo, PushOptions{}); err == nil {
		t.Fatal("a plain push replaced the remote branch")
	}
	for _, lease := range []string{"HEAD", pushed[:12], strings.Repeat("0", 40)} {
		if _, err := Push(repo, PushOptions{Lease: lease}); err == nil {
			t.Errorf("lease %q replaced the remote branch", lease)
		} else if lease == strings.Repeat("0", 40) && !strings.Contains(err.Error(), "moved since it was last fetched") {
			t.Errorf("a stale lease: %v", err)
		}
	}
	if _, err := Push(repo, PushOptions{Lease: pushed}); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.TrimSpace(gitRun(t, origin, "rev-parse", "main")), strings.TrimSpace(gitRun(t, repo, "rev-parse", "HEAD")); got != want {
		t.Errorf("remote at %s, want %s", got, want)
	}
}

// TestHasRemoteWithoutOrigin covers a repository that cannot be pushed.
func TestPushWithoutARemoteFails(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	if _, err := Push(repo, PushOptions{}); err == nil {
		t.Error("pushing without a remote should fail")
	}
}

// TestPushBeforeTheFirstCommitSaysSo: git's answer was "src refspec main does
// not match any", which says nothing to someone who has not committed yet.
func TestPushBeforeTheFirstCommitSaysSo(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	origin := t.TempDir()
	gitRun(t, origin, "init", "-q", "--bare", "--initial-branch=main")
	fresh := t.TempDir()
	gitRun(t, fresh, "init", "-q", "--initial-branch=main")
	gitRun(t, fresh, "remote", "add", "origin", origin)
	_, err := Push(fresh, PushOptions{})
	if err == nil || !strings.Contains(err.Error(), "commit something first") || strings.Contains(err.Error(), "refspec") {
		t.Errorf("push before the first commit: %v", err)
	}
}

// TestRemotesMatchWholeNames covers a repository whose remote is not called
// "origin": a substring test both mismatched "my-origin" and hid a usable
// remote under another name.
func TestRemotesMatchWholeNames(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	gitRun(t, repo, "remote", "add", "my-origin", "https://example.invalid/x.git")

	if got := Remotes(repo); len(got) != 1 || got[0] != "my-origin" {
		t.Errorf("remotes = %v, want [my-origin]", got)
	}
	if got, err := pushRemote(repo, "main"); err != nil || got != "my-origin" {
		t.Errorf("pushRemote = %q, %v; want the sole remote", got, err)
	}

	// Once there is a choice and no origin, the user has to make it.
	gitRun(t, repo, "remote", "add", "other", "https://example.invalid/y.git")
	if _, err := pushRemote(repo, "main"); err == nil {
		t.Error("two remotes and no origin should not be guessed at")
	}

	gitRun(t, repo, "remote", "add", "origin", "https://example.invalid/z.git")
	if got, err := pushRemote(repo, "main"); err != nil || got != "origin" {
		t.Errorf("pushRemote = %q, %v; want origin once it exists", got, err)
	}
}

// TestPushDoesNotPublishAnUnpushedSubmoduleCommit: the push went through and
// recorded a submodule commit its remote did not have, which nobody fetching
// the result could then get.
func TestPushDoesNotPublishAnUnpushedSubmoduleCommit(t *testing.T) {
	t.Parallel()
	bare := func() string {
		dir := t.TempDir()
		cmd := exec.Command("git", "init", "-q", "--bare", "--initial-branch=main")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("bare init failed: %v: %s", err, out)
		}
		return dir
	}
	subOrigin, outerOrigin := bare(), bare()
	inner := newRepo(t)
	gitRun(t, inner, "remote", "add", "origin", subOrigin)
	gitRun(t, inner, "push", "-q", "-u", "origin", "main")
	outer := newRepo(t)
	gitRun(t, outer, "remote", "add", "origin", outerOrigin)
	gitRun(t, outer, "-c", "protocol.file.allow=always", "submodule", "add", "-q", subOrigin, "sub")
	gitRun(t, outer, "commit", "-qm", "add sub")
	gitRun(t, outer, "push", "-q", "-u", "origin", "main")

	sub := filepath.Join(outer, "sub")
	gitRun(t, sub, "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "--allow-empty", "-m", "not pushed")
	gitRun(t, outer, "commit", "-qam", "record sub")
	if _, err := Push(outer, PushOptions{}); err == nil || !strings.Contains(err.Error(), "Push the submodule first") {
		t.Errorf("push = %v, want it refused until the submodule's commit is on its remote", err)
	}
	gitRun(t, sub, "push", "-q", "origin", "HEAD:main")
	if _, err := Push(outer, PushOptions{}); err != nil {
		t.Errorf("with the submodule pushed, the push should go through: %v", err)
	}
}

// TestDiffOfANestedRepositorySaysWhatItIs covers a clone left inside the tree,
// which status lists as one directory. Its diff came back empty, and the
// panel explained an empty diff as a file that matches the last commit.
func TestDiffOfANestedRepositorySaysWhatItIs(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	nested := filepath.Join(repo, "vendor", "lib")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, nested, "init", "-q")
	if err := os.WriteFile(filepath.Join(nested, "a.txt"), []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := Diff(repo, "vendor/lib/")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "separate git repository") {
		t.Errorf("diff = %q, want it to say what the entry is", diff)
	}
}

// TestACopiedFileIsShownAsTheNewFileItIs: with copy detection turned on in
// the user's config, a copy was labelled "modified", counted 0/0 against its
// source, and its diff carried the source's own edits.
func TestACopiedFileIsShownAsTheNewFileItIs(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	gitRun(t, repo, "config", "status.renames", "copies")
	gitRun(t, repo, "config", "diff.renames", "copies")
	write(t, repo, "README.md", "one\ntwo\nthree\nfour\n")
	gitRun(t, repo, "commit", "-qam", "longer")
	write(t, repo, "COPY.md", "one\ntwo\nthree\nfour\n")
	write(t, repo, "README.md", "one\ntwo\nthree\nfour\nfive\n")
	gitRun(t, repo, "add", "-A")

	diff, err := Diff(repo, "COPY.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diff, "README.md") {
		t.Errorf("the copy's diff carried its source's edits:\n%s", diff)
	}
}

// TestRenamedThenDeletedIsListedAsTheFileThatGoes: it was listed under the new
// name, which the last commit never had, with an empty diff. The old name, the
// file a commit actually deletes, had no row.
func TestARenamedThenDeletedFileDiffsAsItsDeletion(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	gitRun(t, repo, "mv", "README.md", "GUIDE.md")
	if err := os.Remove(filepath.Join(repo, "GUIDE.md")); err != nil {
		t.Fatal(err)
	}
	diff, err := Diff(repo, "README.md")
	if err != nil || !strings.Contains(diff, "-hello") {
		t.Errorf("diff = %q, %v; want the deletion", diff, err)
	}
}

// Upstreams asks about the branches configured with an upstream by name, or,
// past manyUpstreams, about every branch, and gives the same either way.
func TestUpstreamsByNameOrAll(t *testing.T) {
	repo := newRepo(t)
	gitRun(t, repo, "branch", "solo")
	gitRun(t, repo, "branch", "--track", "follows", "main")
	gitRun(t, repo, "config", "branch.gone.merge", "refs/heads/main") // a branch deleted, its setting left
	want := map[string]string{"follows": "main"}
	for _, many := range []int{200, 0} {
		manyUpstreams = many
		got, err := Upstreams(repo)
		if err != nil || !maps.Equal(got, want) {
			t.Errorf("past %d: %v %v, want %v", many, got, err, want)
		}
	}
	manyUpstreams = 200
}
