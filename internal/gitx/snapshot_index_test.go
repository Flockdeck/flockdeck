package gitx

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The scratch index a snapshot starts from: copied from the checkout's own,
// or built from HEAD when that cannot be read.

func realIndex(t *testing.T, dir string) string {
	t.Helper()
	p := strings.TrimSpace(gitRun(t, dir, "rev-parse", "--git-path", "index"))
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p
}

// A real index that git cannot read is no reason to give up on the pane: the
// scratch index is built from HEAD instead, and the answer is the same.
func TestSnapshotFallsBackWhenTheIndexCannotBeCopied(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	editLine(t, wt["wa"], "a.txt", 2, "edited")
	indexPath := strings.TrimSpace(gitRun(t, wt["wa"], "rev-parse", "--git-path", "index"))
	if !filepath.IsAbs(indexPath) {
		indexPath = filepath.Join(wt["wa"], indexPath)
	}
	full, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}

	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	env := s.envFor(s.index(wt["wa"]))
	if seeded, _ := seedIndex(ctx, wt["wa"], env, s.index(wt["wa"])); !seeded {
		t.Fatal("an intact index was not taken as readable")
	}
	// A torn copy: the first half of the file. git ls-files lists what it
	// finds in one without complaint, so the checksum is what catches it.
	if err := os.WriteFile(indexPath, full[:len(full)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if seeded, _ := seedIndex(ctx, wt["wa"], env, s.index(wt["wa"])); seeded {
		t.Fatal("a half-written index was taken as readable")
	}
	snap, err := Snapshot(ctx, wt["wa"], s, headOf(ctx, repo), true)
	if err != nil {
		t.Fatalf("snapshot with an unreadable index: %v", err)
	}
	if len(snap.Paths) != 1 || snap.Paths[0] != "a.txt" {
		t.Errorf("paths = %v, want a.txt", snap.Paths)
	}
}

// An index refused for an instant is copied on the second try, and not built from
// HEAD (which would lose the stat cache, and the skip-worktree bits of a sparse
// checkout); a refusal that is not transient, or one that stays, still falls back.
func TestSeededIndexRetriesOnceWhenTheIndexIsRefused(t *testing.T) {
	repo, wt := radarRepo(t, "wa")
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := copyIndexFn
	t.Cleanup(func() { copyIndexFn = old })
	ctx := context.Background()
	idx := s.index(wt["wa"])

	calls := 0
	copyIndexFn = func(from, to string) error {
		calls++
		if calls == 1 {
			return &os.PathError{Op: "open", Path: from, Err: fs.ErrPermission}
		}
		return old(from, to)
	}
	if seeded, _ := seedIndex(ctx, wt["wa"], s.envFor(idx), idx); !seeded || calls != 2 {
		t.Errorf("seeded = %v after %d tries, want seeded on the second", seeded, calls)
	}

	calls = 0
	copyIndexFn = func(from, to string) error {
		calls++
		return &os.PathError{Op: "open", Path: from, Err: fs.ErrPermission}
	}
	if seeded, _ := seedIndex(ctx, wt["wa"], s.envFor(idx), idx); seeded || calls != 2 {
		t.Errorf("a refusal that stays: seeded = %v after %d tries, want not seeded after two", seeded, calls)
	}

	calls = 0
	copyIndexFn = func(from, to string) error {
		calls++
		return errors.New("the index was not read whole")
	}
	if seeded, _ := seedIndex(ctx, wt["wa"], s.envFor(idx), idx); seeded || calls != 1 {
		t.Errorf("a torn copy: seeded = %v after %d tries, want not seeded after one", seeded, calls)
	}
}

// core.splitIndex makes git write sharedindex.<id> into the git directory
// whenever it writes an index, and the fallback for an unreadable index writes
// one. The scratch commands are told not to, so the git directory is as it was.
func TestSnapshotWritesNothingIntoAGitDirWithASplitIndex(t *testing.T) {
	t.Parallel()
	for _, torn := range []bool{false, true} {
		repo, wt := radarRepo(t, "wa")
		gitRun(t, wt["wa"], "config", "core.splitIndex", "true")
		editLine(t, wt["wa"], "a.txt", 2, "edited")
		write(t, wt["wa"], "fresh.txt", "new\n")
		gitRun(t, wt["wa"], "update-index", "--split-index")
		gitDir := strings.TrimSpace(gitRun(t, wt["wa"], "rev-parse", "--git-dir"))
		shared, _ := filepath.Glob(filepath.Join(gitDir, "sharedindex.*"))
		if len(shared) == 0 {
			t.Skip("this git did not make a split index")
		}
		if torn {
			full, err := os.ReadFile(realIndex(t, wt["wa"]))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(realIndex(t, wt["wa"]), full[:len(full)/2], 0o600); err != nil {
				t.Fatal(err)
			}
		}
		before := gitDirState(t, filepath.Join(repo, ".git"))
		snap, _, err := snapOf(t, repo, wt["wa"], true)
		if err != nil {
			t.Fatalf("torn=%v: %v", torn, err)
		}
		if got := sortedPaths(snap.Paths); got != "a.txt,fresh.txt" {
			t.Errorf("torn=%v: paths = %s, want a.txt,fresh.txt", torn, got)
		}
		if after := gitDirState(t, filepath.Join(repo, ".git")); before != after {
			t.Errorf("torn=%v: the git directory changed:\n%s", torn, lineDiff(before, after))
		}
	}
}

// A torn index cannot hide a submodule whose configuration would run a
// program. git ls-files does not check the index's checksum, and given one cut
// short it listed what was left, junk included, or refused, depending on the
// bytes at the cut. The snapshot reads the index it will use instead, here one
// built from HEAD, which holds the submodule whatever the cut, so every cut is
// refused and nothing runs.
func TestATornIndexCannotHideASubmodule(t *testing.T) {
	t.Parallel()
	leaf := newRepo(t) // with a committed README.md
	outer := newRepo(t)
	file := []string{"-c", "protocol.file.allow=always"}
	if out, err := exec.Command("git", append(append([]string{"-C", outer}, file...), "submodule", "add", "-q", "--", filepath.ToSlash(leaf), "sub")...).CombinedOutput(); err != nil {
		t.Skipf("submodules are not usable here: %v: %s", err, out)
	}
	gitRun(t, outer, "commit", "-q", "-m", "add the submodule")
	sub := filepath.Join(outer, "sub")
	m := marker(t)
	gitRun(t, sub, "config", "filter.evil.clean", "touch "+m+" && cat")
	writeIn(t, sub, ".gitattributes", "* filter=evil\n")
	writeIn(t, sub, "README.md", "hello and a good deal more\n")

	gitRun(t, outer, "config", "core.splitIndex", "true")
	writeIn(t, outer, "fresh.txt", "new\n")
	gitRun(t, outer, "update-index", "--split-index")
	full, err := os.ReadFile(realIndex(t, outer))
	if err != nil {
		t.Fatal(err)
	}
	for _, cut := range []int{len(full) / 2, len(full) / 3, 2 * len(full) / 3, len(full) - 21, 40} {
		if err := os.WriteFile(realIndex(t, outer), full[:cut], 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := snapOf(t, outer, outer, true)
		if unsafe := (*UnsafeConfigError)(nil); !errors.As(err, &unsafe) {
			t.Errorf("cut at %d of %d: %v, want the submodule's config refused", cut, len(full), err)
		}
		if _, err := os.Stat(m); err == nil {
			t.Fatalf("cut at %d of %d: the submodule's clean filter ran", cut, len(full))
		}
	}
}

// index.skipHash writes an index whose checksum is zeros. It is copied and read
// rather than sent to the fallback every refresh.
func TestAnIndexWithSkipHashIsSeeded(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	gitRun(t, wt["wa"], "config", "index.skipHash", "true")
	editLine(t, wt["wa"], "a.txt", 2, "edited")
	gitRun(t, wt["wa"], "add", "a.txt")
	data, err := os.ReadFile(realIndex(t, wt["wa"]))
	if err != nil {
		t.Fatal(err)
	}
	if !indexIsWhole(data) {
		t.Fatal("an index written with index.skipHash is not taken as whole")
	}
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if seeded, _ := seedIndex(context.Background(), wt["wa"], s.envFor(s.index(wt["wa"])), s.index(wt["wa"])); !seeded {
		t.Error("the index was not seeded")
	}
	// And a copy that is cut short is still refused where there is a checksum.
	if indexIsWhole(data[:len(data)-30]) && !strings.HasSuffix(string(data[:len(data)-30]), strings.Repeat("\x00", 20)) {
		t.Error("a cut index was taken as whole")
	}
}

// The copy keeps the real index's modification time. A copy stamped now would
// pass an edit made in the same instant as the index was written as unchanged.
func TestSeededIndexKeepsTheRealOnesTime(t *testing.T) {
	t.Parallel()
	_, wt := radarRepo(t, "wa")
	real := realIndex(t, wt["wa"])
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(real, old, old); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "idx")
	if err := copyIndex(real, to); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(to)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(old) {
		t.Errorf("the copy's time is %v, want the original's %v", info.ModTime(), old)
	}
}

// A repository using SHA-256 has a 32 byte checksum on its index, 64 digit ids.
func TestSnapshotsInASHA256Repository(t *testing.T) {
	t.Parallel()
	skipWithoutMergeTree(t)
	repo := t.TempDir()
	if out, err := runGit(repo, "init", "-q", "--initial-branch=main", "--object-format=sha256"); err != nil {
		t.Skipf("no SHA-256 repositories here: %v %s", err, out)
	}
	for _, kv := range [][2]string{{"user.email", "t@example.com"}, {"user.name", "T"}, {"commit.gpgsign", "false"}} {
		gitRun(t, repo, "config", kv[0], kv[1])
	}
	write(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n7\n8\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "base")
	trees := map[string]string{}
	for _, name := range []string{"wa", "wb"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := AddNewBranch(repo, dir, name); err != nil {
			t.Skipf("no worktrees in a SHA-256 repository: %v", err)
		}
		trees[name] = dir
	}
	editLine(t, trees["wa"], "a.txt", 4, "A")
	editLine(t, trees["wb"], "a.txt", 5, "B")
	commitAll(t, trees["wb"], "b")

	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	base := headOf(ctx, repo)
	sa, err := Snapshot(ctx, trees["wa"], s, base, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(sa.Commit) != 64 {
		t.Errorf("snapshot id %q is not a SHA-256 id", sa.Commit)
	}
	if seeded, _ := seedIndex(ctx, trees["wa"], s.envFor(s.index(trees["wa"])), s.index(trees["wa"])); !seeded {
		t.Error("a SHA-256 index was not seeded")
	}
	sb, err := Snapshot(ctx, trees["wb"], s, base, false)
	if err != nil {
		t.Fatal(err)
	}
	_, conflict, err := MergeTree(ctx, repo, s, sa.Commit, sb.Commit)
	if err != nil || !conflict {
		t.Errorf("conflict = %v, err = %v, want a conflict", conflict, err)
	}
}

func committedRepoAt(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	write(t, dir, "x.txt", "x\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "inside")
}

// snapTree lists the paths of the snapshot's tree, with the mode of each.
func snapTree(t *testing.T, s *Scratch, dir string, snap Snap) string {
	t.Helper()
	var out bytes.Buffer
	if _, err := runToEnv(context.Background(), commandTimeout, dir, s.env, nil, &out, "ls-tree", "-r", snap.Tree); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// With the index unreadable the scratch index is built from HEAD, and a repository
// somebody staged and did not commit is still one of the checkout's changes.
func TestAStagedRepositoryIsKeptWhenTheIndexIsBuiltFromHead(t *testing.T) {
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	committedRepoAt(t, filepath.Join(dir, "sub"))
	gitRun(t, dir, "add", "sub")
	editLine(t, dir, "a.txt", 4, "edited")
	old := copyIndexFn
	t.Cleanup(func() { copyIndexFn = old })
	copyIndexFn = func(from, to string) error { return os.ErrPermission }
	snap, s, err := snapOf(t, repo, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if tree := snapTree(t, s, dir, snap); !strings.Contains(tree, "160000") || !strings.Contains(tree, "sub") {
		t.Errorf("the staged repository is not in the tree: %s", tree)
	}
}

// A gitlink somebody staged in the checkout's own index and has not committed is a
// change of the checkout's, and is kept when the index is copied: only the repositories
// that git add itself found are taken out.
func TestAStagedRepositoryAbsentFromHeadIsKeptWhenTheIndexIsCopied(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	dir := wt["wa"]
	committedRepoAt(t, filepath.Join(dir, "sub"))
	gitRun(t, dir, "add", "sub")
	editLine(t, dir, "a.txt", 4, "edited")
	snap, s, err := snapOf(t, repo, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if tree := snapTree(t, s, dir, snap); !strings.Contains(tree, "160000") || !strings.Contains(tree, "sub") {
		t.Errorf("the staged repository is not in the tree: %s", tree)
	}
}
