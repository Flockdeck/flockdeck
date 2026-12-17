package vcs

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
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx/gitxtest"
	"github.com/jmwri/flockdeck/internal/testiso"
)

var git = gittest.Run

func TestMain(m *testing.M) {
	// A blame or line history that runs longer than its limit is refused as
	// too large. On a machine busy with other tests a small one passed 10 s,
	// so the tests allow a minute; the ones that test the refusal shorten it.
	blameTimeout, lineLogTimeout = time.Minute, time.Minute
	// Before testiso, which moves the home folders and keeps GIT_CONFIG_GLOBAL.
	restore, err := gitxtest.Isolate()
	if err != nil {
		fmt.Fprintln(os.Stderr, "vcs tests:", err)
		os.Exit(1)
	}
	code := testiso.Main(m)
	restore()
	template.Remove()
	gittest.RemoveTemplates()
	os.Exit(code)
}

var ctx = context.Background()

func write(t testing.TB, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setup(t testing.TB, dir string) {
	t.Helper()
	git(t, dir, "config", "user.name", "Test")
	git(t, dir, "config", "user.email", "test@example.invalid")
	git(t, dir, "config", "core.autocrlf", "false")
}

// template is the checkout and remote repos copies for each test.
var template = gitxtest.NewTemplate(func(t testing.TB, root string) {
	remote, work := filepath.Join(root, "remote"), filepath.Join(root, "work")
	git(t, root, "init", "--bare", "--initial-branch=main", remote)
	git(t, root, "init", "--initial-branch=main", work)
	setup(t, work)
	write(t, work, "a.txt", "one\n")
	write(t, work, "old name.txt", "moved\nfile\nkeeps\nits\nlines\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-m", "first")
	git(t, work, "remote", "add", "origin", filepath.ToSlash(remote))
	git(t, work, "push", "-u", "origin", "main")
})

// repos returns a checkout with one commit, and the bare remote it was pushed
// to.
func repos(t *testing.T) (work, remote string) {
	t.Helper()
	root := template.Copy(t)
	return filepath.Join(root, "work"), filepath.Join(root, "remote")
}

func status(t *testing.T, dir string) proto.StatusResult {
	t.Helper()
	st, err := Status(ctx, "p", dir)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func lines(st proto.StatusResult) []string {
	var out []string
	for _, c := range st.Changes {
		s := c.Index + c.Worktree + " " + c.Path
		if c.From != "" {
			s += " <- " + c.From
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func wantStatus(t *testing.T, dir string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := lines(status(t, dir)); !slices.Equal(got, want) {
		t.Errorf("status %q, want %q", got, want)
	}
}

// linkFolder makes the folder at a link to the folder to: a junction on
// Windows, which needs no privilege, and a symbolic link elsewhere. The test
// is skipped where neither can be made.
func linkFolder(t *testing.T, at, to string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
			t.Skipf("mklink: %v %s", err, out)
		}
	} else if err := os.Symlink(to, at); err != nil {
		t.Skip(err)
	}
}

func code(t *testing.T, err error, want proto.Code) *proto.Error {
	t.Helper()
	var pe *proto.Error
	if !errors.As(err, &pe) || pe.Code != want {
		t.Fatalf("error %v, want code %s", err, want)
	}
	return pe
}

func TestStatusAndDiff(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	st := status(t, work)
	if st.Checkout.Branch != "main" || st.Checkout.Dirty || st.Head != git(t, work, "rev-parse", "HEAD") || st.Changes == nil || st.Checkout.ProjectID != "p" {
		t.Errorf("clean status %+v", st)
	}
	write(t, work, "a.txt", "two\n")
	write(t, work, "new dir/ü.txt", "fresh\n")
	git(t, work, "mv", "old name.txt", "renamed.txt")
	wantStatus(t, work, ".M a.txt", "?? new dir/ü.txt", "R. renamed.txt <- old name.txt")

	for _, c := range []struct {
		path string
		side Side
		want string
	}{
		{"a.txt", SinceCommit, "+two"},
		{"new dir/ü.txt", SinceCommit, "+fresh"},
		{"new dir/ü.txt", Unstaged, "+fresh"},
		{"renamed.txt", Staged, "rename from old name.txt"},
	} {
		d, err := Diff(ctx, work, c.path, c.side)
		if err != nil || !strings.Contains(d.Diff, c.want) || d.Binary || d.Truncated {
			t.Errorf("diff %s: %v %+v", c.path, err, d)
		}
	}
	if d, err := Diff(ctx, work, "a.txt", Staged); err != nil || d.Diff != "" {
		t.Errorf("staged diff of an unstaged file: %v %q", err, d.Diff)
	}
	write(t, work, "bin", "a\x00b")
	git(t, work, "add", "bin")
	if d, err := Diff(ctx, work, "bin", Staged); err != nil || !d.Binary {
		t.Errorf("binary: %v %+v", err, d)
	}
	write(t, work, "a.txt", strings.Repeat("a long line of text\n", 40000))
	if d, err := Diff(ctx, work, "a.txt", SinceCommit); err != nil || !d.Truncated || len(d.Diff) > maxDiff {
		t.Errorf("large: %v truncated %v, %d bytes", err, d.Truncated, len(d.Diff))
	}
}

// Diff and Revert check their paths; TestCheckPathTable has the full list.
func TestPathsMayNotLeaveTheCheckout(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	for _, p := range []string{"../x", "/etc/passwd", ".git/config"} {
		_, err := Diff(ctx, work, p, SinceCommit)
		code(t, err, proto.CodeInvalid)
		code(t, Revert(ctx, work, []string{p}), proto.CodeInvalid)
	}
}

func TestCommitOnlyTheChosenPaths(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "two\n")
	write(t, work, "new.txt", "new\n")
	write(t, work, "other.txt", "staged, not chosen\n")
	git(t, work, "add", "other.txt")
	git(t, work, "mv", "old name.txt", "renamed.txt")
	head := status(t, work).Head

	_, err := Commit(ctx, work, []string{"a.txt"}, "  ", head)
	code(t, err, proto.CodeInvalid)
	_, err = Commit(ctx, work, []string{"a.txt"}, "m", strings.Repeat("0", 40))
	code(t, err, proto.CodeConflict)
	_, err = Commit(ctx, work, nil, "m", head)
	code(t, err, proto.CodeInvalid)

	res, err := Commit(ctx, work, []string{"a.txt", "new.txt", "renamed.txt"}, "second\n\nbody", head)
	if err != nil {
		t.Fatal(err)
	}
	if res.Commit != git(t, work, "rev-parse", "HEAD") {
		t.Errorf("commit id %q", res.Commit)
	}
	got := git(t, work, "show", "--name-status", "--format=%s", "HEAD")
	for _, want := range []string{"second", "a.txt", "new.txt", "old name.txt\trenamed.txt"} {
		if !strings.Contains(got, want) {
			t.Errorf("commit lacks %q:\n%s", want, got)
		}
	}
	wantStatus(t, work, "A. other.txt")
}

func TestCommitOfALineEndingChangeSaysThereIsNothing(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "config", "core.autocrlf", "true")
	write(t, work, "a.txt", "one\n")
	git(t, work, "add", "a.txt")
	git(t, work, "commit", "--allow-empty", "-m", "base")
	// A checkout writes CRLF; the same text goes back with LF.
	if err := os.Remove(filepath.Join(work, "a.txt")); err != nil {
		t.Fatal(err)
	}
	git(t, work, "checkout", "--", "a.txt")
	write(t, work, "a.txt", "one\n")
	wantStatus(t, work, ".M a.txt")

	_, err := Commit(ctx, work, []string{"a.txt"}, "m", "")
	if pe := code(t, err, proto.CodeGit); pe.Message != "Git found nothing to commit in the files you ticked." || pe.Detail != "" {
		t.Errorf("commit: %+v", pe)
	}
}

func TestStageAndStagedDeletion(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "two\n")
	if err := Stage(ctx, work, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	git(t, work, "rm", "--quiet", "old name.txt")
	wantStatus(t, work, "M. a.txt", "D. old name.txt")
	if err := Stage(ctx, work, []string{"old name.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, work, []string{"a.txt", "old name.txt"}, "m", ""); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, work)
}

func TestRevert(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "two\n")
	write(t, work, "untracked.txt", "x\n")
	write(t, work, "added.txt", "y\n")
	git(t, work, "add", "added.txt")
	git(t, work, "mv", "old name.txt", "renamed.txt")
	if err := Revert(ctx, work, []string{"a.txt", "untracked.txt", "added.txt", "renamed.txt"}); err != nil {
		t.Fatal(err)
	}
	// What is not in the last commit is unstaged and kept.
	wantStatus(t, work, "?? added.txt", "?? renamed.txt")
	if b, err := os.ReadFile(filepath.Join(work, "a.txt")); err != nil || string(b) != "one\n" {
		t.Errorf("a.txt = %q, %v", b, err)
	}
}

// Reverting the untracked files of a new folder used to leave the folder.
func TestRevertOfNewFilesTakesTheirEmptyFolders(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "new/deep/x.txt", "x\n")
	write(t, work, "new/y.txt", "y\n")
	write(t, work, "kept/z.txt", "z\n")
	write(t, work, "kept/w.txt", "w\n")
	if err := Revert(ctx, work, []string{"new/deep/x.txt", "new/y.txt", "kept/z.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "new")); !os.IsNotExist(err) {
		t.Errorf("the new folder stayed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "kept", "w.txt")); err != nil {
		t.Errorf("a folder with something else in it went: %v", err)
	}
	wantStatus(t, work, "?? kept/w.txt")
}

func TestSubfolderCheckout(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "sub/in.txt", "1\n")
	write(t, work, "a.txt", "outside\n")
	sub := filepath.Join(work, "sub")
	wantStatus(t, sub, "?? in.txt")
	if _, err := Commit(ctx, sub, []string{"in.txt"}, "m", ""); err != nil {
		t.Fatal(err)
	}
	write(t, work, "sub/in.txt", "2\n")
	if d, err := Diff(ctx, sub, "in.txt", SinceCommit); err != nil || !strings.Contains(d.Diff, "b/in.txt") {
		t.Errorf("diff: %v %q", err, d.Diff)
	}
	wantStatus(t, work, ".M a.txt", ".M sub/in.txt")
}

func TestPushRejectedThenPull(t *testing.T) {
	t.Parallel()
	work, remote := repos(t)
	other := t.TempDir()
	git(t, other, "clone", remote, ".")
	setup(t, other)
	write(t, other, "theirs.txt", "t\n")
	git(t, other, "add", "-A")
	git(t, other, "commit", "-m", "theirs")
	if _, err := Push(ctx, other, proto.PushParams{}); err != nil {
		t.Fatal(err)
	}

	if _, err := Fetch(ctx, work); err != nil {
		t.Fatal(err)
	}
	if st := status(t, work); st.Checkout.Behind != 1 || st.Checkout.Ahead != 0 {
		t.Errorf("after fetch %+v", st.Checkout)
	}
	if _, err := Pull(ctx, work, ""); err != nil {
		t.Fatal(err)
	}
	write(t, other, "theirs.txt", "again\n")
	git(t, other, "commit", "-am", "more")
	git(t, other, "push")
	write(t, work, "a.txt", "mine\n")
	if _, err := Commit(ctx, work, []string{"a.txt"}, "mine", ""); err != nil {
		t.Fatal(err)
	}
	_, err := Push(ctx, work, proto.PushParams{})
	if pe := code(t, err, proto.CodeGit); !strings.Contains(pe.Message, "rejected") || pe.Detail == "" {
		t.Errorf("rejected push: %+v", pe)
	}
	_, err = Pull(ctx, work, "")
	if e := code(t, err, proto.CodeConflict); e == nil || e.Detail != "diverged" {
		t.Fatalf("pull of diverged branches: %v", err)
	}

	b, err := Branches(ctx, work)
	if err != nil || b.Current != "main" || !slices.Contains(b.Branches, "main") {
		t.Errorf("branches %+v, %v", b, err)
	}
}

func TestHookFailureCarriesItsOutput(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, ".git/hooks/pre-commit", "#!/bin/sh\nfor i in 1 2 3 4 5 6 7 8; do echo line $i >&2; done\nexit 1\n")
	if runtime.GOOS != "windows" {
		os.Chmod(filepath.Join(work, ".git/hooks/pre-commit"), 0o700)
	}
	write(t, work, "a.txt", "two\n")
	_, err := Commit(ctx, work, []string{"a.txt"}, "m", "")
	if pe := code(t, err, proto.CodeGit); !strings.Contains(pe.Detail, "line 8") {
		t.Errorf("detail %q", pe.Detail)
	}
}

func TestNotARepositoryAndNoRemote(t *testing.T) {
	t.Parallel()
	_, err := Status(ctx, "p", t.TempDir())
	code(t, err, proto.CodeNotFound)
	dir := t.TempDir()
	git(t, dir, "init", "--initial-branch=main")
	setup(t, dir)
	write(t, dir, "f", "1\n")
	st := status(t, dir)
	if st.Head != "" || st.Checkout.Branch != "main" {
		t.Errorf("unborn %+v", st)
	}
	if _, err := Commit(ctx, dir, []string{"f"}, "first", ""); err != nil {
		t.Fatal(err)
	}
	_, err = Push(ctx, dir, proto.PushParams{})
	code(t, err, proto.CodeGit)
}

// Unstage takes what is staged back out of the index and leaves the working
// tree as it is.
func TestUnstage(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "two\n")
	git(t, work, "add", "a.txt")
	write(t, work, "a.txt", "three\n")
	write(t, work, "added.txt", "y\n")
	git(t, work, "add", "added.txt")
	git(t, work, "mv", "old name.txt", "renamed.txt")
	wantStatus(t, work, "MM a.txt", "A. added.txt", "R. renamed.txt <- old name.txt")
	if err := Unstage(ctx, work, []string{"a.txt", "added.txt", "renamed.txt"}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, work, ".M a.txt", "?? added.txt", ".D old name.txt", "?? renamed.txt")
	if b, err := os.ReadFile(filepath.Join(work, "a.txt")); err != nil || string(b) != "three\n" {
		t.Errorf("a.txt = %q, %v", b, err)
	}

	git(t, work, "rm", "--quiet", "--cached", "a.txt")
	wantStatus(t, work, "D. a.txt", "?? a.txt", "?? added.txt", ".D old name.txt", "?? renamed.txt")
	if err := Unstage(ctx, work, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, work, ".M a.txt", "?? added.txt", ".D old name.txt", "?? renamed.txt")

	code(t, Unstage(ctx, work, []string{"a.txt"}), proto.CodeConflict)
	code(t, Unstage(ctx, work, []string{"added.txt"}), proto.CodeConflict)
	code(t, Unstage(ctx, work, []string{"../x"}), proto.CodeInvalid)
}

func TestUnstageBeforeTheFirstCommit(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	git(t, work, "init", "--initial-branch=main")
	setup(t, work)
	write(t, work, "a.txt", "a\n")
	git(t, work, "add", "a.txt")
	if err := Unstage(ctx, work, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, work, "?? a.txt")
}

func TestAConflictedFileIsNotUnstaged(t *testing.T) {
	t.Parallel()
	work := conflicted(t)
	code(t, Unstage(ctx, work, []string{"a.txt"}), proto.CodeConflict)
}

// Reverting a new file took the folder it was in whenever that was left
// empty, also one in the last commit whose files had been deleted.
func TestRevertKeepsATrackedFolderLeftEmpty(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "src/keep.txt", "k\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-m", "src")
	if err := os.Remove(filepath.Join(work, "src", "keep.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, work, "src/new.txt", "n\n")
	if err := Revert(ctx, work, []string{"src/new.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "src")); err != nil {
		t.Errorf("the tracked folder went: %v", err)
	}
	wantStatus(t, work, ".D src/keep.txt")
}
