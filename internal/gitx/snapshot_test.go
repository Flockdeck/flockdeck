package gitx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// radarRepo is newRepo with a thirty line file, committed, and the worktrees
// named, each on a branch of the same name. The first is the main checkout.
// A git too old for merge-tree skips the test.
func radarRepo(t *testing.T, names ...string) (repo string, trees map[string]string) {
	t.Helper()
	repo = newRepo(t)
	skipWithoutMergeTree(t)
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	write(t, repo, "a.txt", strings.Join(lines, "\n")+"\n")
	write(t, repo, "b.txt", "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n")
	write(t, repo, "bin.dat", "\x00\x01\x02 base\x00\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "base files")
	trees = map[string]string{}
	for _, name := range names {
		dir := filepath.Join(t.TempDir(), name)
		if err := AddNewBranch(repo, dir, name); err != nil {
			t.Fatal(err)
		}
		trees[name] = dir
	}
	return repo, trees
}

func editLine(t *testing.T, dir, name string, n int, text string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	lines[n-1] = text
	write(t, dir, name, strings.Join(lines, "\n"))
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-m", msg)
}

// What matters here is the snapshot's whole idea: nothing of the checkout is
// touched. Its index is byte for byte what it was and no lock is left, no
// object is added to the repository, and the scratch is gone after Close.
func TestSnapshotLeavesTheCheckoutAlone(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	write(t, wt["wa"], "fresh.txt", "new\n")
	editLine(t, wt["wa"], "a.txt", 2, "edited")

	indexPath := strings.TrimSpace(gitRun(t, wt["wa"], "rev-parse", "--git-path", "index"))
	if !filepath.IsAbs(indexPath) {
		indexPath = filepath.Join(wt["wa"], indexPath)
	}
	before, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	statBefore, _ := os.Stat(indexPath)
	gitDirBefore := gitDirState(t, filepath.Join(repo, ".git"))

	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	snap, err := Snapshot(ctx, wt["wa"], s, headOf(ctx, repo), true)
	if err != nil {
		t.Fatal(err)
	}
	got := append([]string{}, snap.Paths...)
	sort.Strings(got)
	if strings.Join(got, ",") != "a.txt,fresh.txt" {
		t.Errorf("paths = %v, want a.txt and fresh.txt", got)
	}

	after, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("the checkout's index was changed")
	}
	if statAfter, _ := os.Stat(indexPath); !statAfter.ModTime().Equal(statBefore.ModTime()) {
		t.Error("the checkout's index was rewritten")
	}
	if _, err := os.Stat(indexPath + ".lock"); err == nil {
		t.Error("the checkout's index lock was left behind")
	}
	if gitDirAfter := gitDirState(t, filepath.Join(repo, ".git")); gitDirBefore != gitDirAfter {
		t.Errorf("the repository git directory changed:\n%s", lineDiff(gitDirBefore, gitDirAfter))
	}
	// And the working tree still says the same to git.
	if st := StatusOf(wt["wa"]); st.Dirty != 1 || st.Untracked != 1 {
		t.Errorf("status after = %+v, want 1 changed and 1 untracked", st)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.root); !os.IsNotExist(err) {
		t.Errorf("the scratch directory is still there: %v", err)
	}
}

// gitDirState lists everything under a git directory with each file's size and
// modification time, so that a file written, rewritten or removed there shows.
// The time of an object file or a shared index is left out: git sets it again,
// on a file it finds it would have written, to keep gc from pruning what it
// just used, and that is the one thing it does to the real git directory that
// cannot be turned off. Their names and sizes still are listed.
func gitDirState(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		mtime := info.ModTime().UnixNano()
		if strings.HasPrefix(rel, "objects/") || strings.Contains(filepath.Base(rel), "sharedindex.") {
			mtime = 0
		}
		lines = append(lines, fmt.Sprintf("%s %d %d", rel, info.Size(), mtime))
		return nil
	})
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// A checkout with nothing against the base is not snapshotted, and a branch
// whose work is all committed is, without a scratch index.
func TestSnapshotOfCleanAndCommittedCheckouts(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	base := headOf(ctx, repo)

	if snap, err := Snapshot(ctx, wt["wa"], s, base, false); err != nil || !snap.Empty {
		t.Errorf("a clean checkout at the base: %+v, %v, want Empty", snap, err)
	}

	write(t, wt["wb"], "c.txt", "committed\n")
	commitAll(t, wt["wb"], "work")
	snap, err := Snapshot(ctx, wt["wb"], s, base, false)
	if err != nil || snap.Empty || len(snap.Paths) != 1 || snap.Paths[0] != "c.txt" {
		t.Errorf("a committed branch: %+v, %v, want c.txt", snap, err)
	}
	if head := strings.TrimSpace(gitRun(t, wt["wb"], "rev-parse", "HEAD")); snap.Commit != head {
		t.Errorf("a checkout with nothing uncommitted should be snapshotted as its HEAD, got %s", snap.Commit)
	}
}

// Before the first commit there is no HEAD to stand on.
func TestSnapshotOfAnUnbornCheckoutFails(t *testing.T) {
	t.Parallel()
	if !gitAvailable() {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "--initial-branch=main")
	write(t, dir, "x.txt", "x\n")
	common, err := CommonDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if snap, err := Snapshot(context.Background(), dir, s, "", true); err == nil {
		t.Errorf("snapshot of an unborn branch = %+v, want an error", snap)
	}
}

func TestSnapshotRefusesATreeOfTooManyChanges(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	for i := 0; i <= MaxSnapshotFiles; i++ {
		write(t, wt["wa"], fmt.Sprintf("gen-%04d.txt", i), "x\n")
	}
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	_, err = Snapshot(ctx, wt["wa"], s, headOf(ctx, repo), true)
	if !errors.Is(err, ErrTooManyFiles) {
		t.Errorf("err = %v, want ErrTooManyFiles", err)
	}
}

// lineDiff says which lines of a and b are in one and not the other.
func lineDiff(a, b string) string {
	in := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, l := range strings.Split(s, "\n") {
			m[l] = true
		}
		return m
	}
	ma, mb := in(a), in(b)
	var out []string
	for l := range ma {
		if !mb[l] {
			out = append(out, "- "+l)
		}
	}
	for l := range mb {
		if !ma[l] {
			out = append(out, "+ "+l)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// A checkout holding one file past the size limit is not copied into the
// scratch store: Snapshot says ErrTooBig before git add reads it.
func TestSnapshotRefusesAFileOverTheSizeLimit(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	big := make([]byte, maxSnapshotFileBytes+1)
	if err := os.WriteFile(filepath.Join(wt["wa"], "dump.bin"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	snap, s, err := snapOf(t, repo, wt["wa"], true)
	if !errors.Is(err, ErrTooBig) {
		t.Fatalf("err = %v, want ErrTooBig", err)
	}
	if snap.Commit != "" {
		t.Errorf("a snapshot was made: %+v", snap)
	}
	// Nothing was written to the scratch object store.
	if n := countFiles(t, filepath.Join(s.root, "obj")); n > 1 {
		t.Errorf("%d files in the scratch object store, want only the alternates file", n)
	}
	// The same name with a small file in it is copied as usual.
	if err := os.WriteFile(filepath.Join(wt["wa"], "dump.bin"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := snapOf(t, repo, wt["wa"], true); err != nil {
		t.Errorf("a small file: %v", err)
	}
}

func countFiles(t *testing.T, root string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestCheckSizeAddsUpTheFilesAndSkipsWhatIsNotOne(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, f := range []string{"a", "b", "c"} {
		write(t, dir, f, strings.Repeat("x", 10))
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	listed := []string{"a", "b", "c", "gone", "sub", "nested/", ""}
	if err := checkSize(dir, listed, 10, 30); err != nil {
		t.Errorf("30 bytes against 30: %v", err)
	}
	if err := checkSize(dir, listed, 10, 29); !errors.Is(err, ErrTooBig) {
		t.Errorf("30 bytes against 29: %v, want ErrTooBig", err)
	}
	if err := checkSize(dir, listed, 9, 1000); !errors.Is(err, ErrTooBig) {
		t.Errorf("a 10 byte file against 9: %v, want ErrTooBig", err)
	}
}

// headOf is the commit the repository's checkout is on, the base the radar
// compares worktrees against; "" when it has none.
func headOf(ctx context.Context, repo string) string {
	id, _ := ReadOnly(ctx, repo, "rev-parse", "HEAD")
	return strings.TrimSpace(id)
}

func sortedPaths(p []string) string {
	got := append([]string{}, p...)
	sort.Strings(got)
	return strings.Join(got, ",")
}

// snapOf makes a scratch and snapshots dir in it, for a test that looks at one.
func snapOf(t *testing.T, repo, dir string, dirty bool) (Snap, *Scratch, error) {
	t.Helper()
	common, err := CommonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	snap, err := Snapshot(ctx, dir, s, headOf(ctx, repo), dirty)
	return snap, s, err
}

// Seeding a sparse checkout keeps its skip-worktree entries, so the directories
// that were never checked out are not read as deleted. An unreadable index in
// one is not rebuilt from HEAD, which would read them so: it is an error, and
// the radar keeps what it knew.
func TestSnapshotOfASparseCheckout(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	if err := os.MkdirAll(filepath.Join(repo, "keep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "skip"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "keep/x.txt", "x\n")
	write(t, repo, "skip/y.txt", "y\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "dirs")
	gitRun(t, wt["wa"], "merge", "-q", "main")
	if out, err := runGit(wt["wa"], "sparse-checkout", "set", "--cone", "keep"); err != nil {
		t.Skipf("sparse-checkout is not available: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(wt["wa"], "skip", "y.txt")); err == nil {
		t.Skip("the sparse checkout left the skipped directory on disk")
	}
	write(t, wt["wa"], "keep/x.txt", "edited\n")

	snap, _, err := snapOf(t, repo, wt["wa"], true)
	if err != nil {
		t.Fatal(err)
	}
	if got := sortedPaths(snap.Paths); got != "keep/x.txt" {
		t.Errorf("paths = %s, want only keep/x.txt: the skipped directory was read as deleted", got)
	}

	full, _ := os.ReadFile(realIndex(t, wt["wa"]))
	if err := os.WriteFile(realIndex(t, wt["wa"]), full[:len(full)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if snap, _, err := snapOf(t, repo, wt["wa"], true); err == nil {
		t.Errorf("a sparse checkout with an unreadable index was snapshotted from HEAD: %v", snap.Paths)
	}
}

func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// A checkout in the middle of a merge, cherry-pick or revert, or with files
// unmerged by a stash pop, has conflict markers in its files and is not
// snapshotted.
func TestSnapshotRefusesACheckoutInTheMiddleOfAnOperation(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"merge", "cherry-pick", "revert", "stash pop"} {
		repo, wt := radarRepo(t, "wa", "wb")
		editLine(t, wt["wb"], "a.txt", 5, "from b")
		commitAll(t, wt["wb"], "b")
		dir := wt["wa"]
		switch how {
		case "merge":
			editLine(t, dir, "a.txt", 5, "from a")
			commitAll(t, dir, "a")
			_, _ = runGit(dir, "merge", "wb")
		case "cherry-pick":
			editLine(t, dir, "a.txt", 5, "from a")
			commitAll(t, dir, "a")
			_, _ = runGit(dir, "cherry-pick", "wb")
		case "revert":
			// Reverting the commit b made, after a has built on it.
			gitRun(t, dir, "merge", "-q", "wb")
			editLine(t, dir, "a.txt", 5, "built on b")
			commitAll(t, dir, "a builds on it")
			_, _ = runGit(dir, "revert", "--no-edit", "wb~0")
		case "stash pop":
			editLine(t, dir, "a.txt", 5, "stashed")
			gitRun(t, dir, "stash")
			editLine(t, dir, "a.txt", 5, "committed")
			commitAll(t, dir, "a")
			_, _ = runGit(dir, "stash", "pop")
		}
		if out, _ := runGit(dir, "ls-files", "--unmerged"); strings.TrimSpace(out) == "" {
			t.Logf("%s: no unmerged files were made, so there is nothing to check", how)
			continue
		}
		_, _, err := snapOf(t, repo, dir, true)
		if !errors.Is(err, ErrMidOperation) {
			t.Errorf("%s: err = %v, want ErrMidOperation", how, err)
		}
	}
}

// A call without a scratch directory, or after it was closed, is an error, and
// not a nil dereference in whichever goroutine made it.
func TestNoScratchIsAnErrorNotAPanic(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	ctx := context.Background()
	if _, _, err := MergeTree(ctx, repo, nil, "a", "b"); err == nil {
		t.Error("MergeTree with no scratch returned no error")
	}
	if _, err := Snapshot(ctx, wt["wa"], nil, "", true); err == nil {
		t.Error("Snapshot with no scratch returned no error")
	}
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, _, err := MergeTree(ctx, repo, s, "a", "b"); err == nil {
		t.Error("MergeTree with a closed scratch returned no error")
	}
}

// Only exit status 1 from merge-base is "no common history". A base git cannot
// find is an error, which the radar reads as unknown and not as nothing to
// compare, which it would then remember.
func TestSnapshotMergeBaseErrorsAreNotEmpty(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	editLine(t, wt["wa"], "a.txt", 2, "edited")
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()

	missing := strings.Repeat("0", 40)
	if snap, err := Snapshot(ctx, wt["wa"], s, missing, false); err == nil {
		t.Errorf("a base that is not there: %+v, want an error", snap)
	}

	// A commit with no history in common is the one case that is "nothing".
	orphan := strings.TrimSpace(gitRun(t, repo, "commit-tree", "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "-m", "unrelated"))
	if snap, err := Snapshot(ctx, wt["wa"], s, orphan, false); err != nil || !snap.Empty {
		t.Errorf("a base with no common history: %+v, %v, want Empty", snap, err)
	}
}

// merge-tree names each of these as an exit it reached from a state the
// snapshot has to refuse: a merge finished by hand and not committed, a rebase
// stopped with nothing unmerged, and a merge that stopped before committing.
// Their index has no unmerged entry, so only the git directory says so.
func TestSnapshotRefusesWhatOnlyTheGitDirectoryShows(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"resolved merge", "merge --no-commit", "rebase stopped"} {
		repo, wt := radarRepo(t, "wa", "wb")
		dir := wt["wa"]
		editLine(t, wt["wb"], "a.txt", 5, "from b")
		commitAll(t, wt["wb"], "b")
		switch how {
		case "resolved merge":
			editLine(t, dir, "a.txt", 5, "from a")
			commitAll(t, dir, "a")
			_, _ = runGit(dir, "merge", "wb")
			editLine(t, dir, "a.txt", 5, "resolved")
			gitRun(t, dir, "add", "a.txt")
		case "merge --no-commit":
			editLine(t, dir, "a.txt", 20, "from a")
			commitAll(t, dir, "a")
			gitRun(t, dir, "merge", "--no-commit", "--no-ff", "wb")
		case "rebase stopped":
			write(t, dir, "one.txt", "1\n")
			commitAll(t, dir, "one")
			write(t, dir, "two.txt", "2\n")
			commitAll(t, dir, "two")
			cmd := exec.Command("git", "rebase", "-i", "main")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GIT_SEQUENCE_EDITOR=sed -i.bak 1s/pick/edit/")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Logf("%s: rebase said %v %s", how, err, out)
			}
		}
		if out, _ := runGit(dir, "ls-files", "--unmerged"); strings.TrimSpace(out) != "" {
			t.Fatalf("%s: setup left unmerged files, so the index would catch it: %s", how, out)
		}
		gitDir := strings.TrimSpace(gitRun(t, dir, "rev-parse", "--git-dir"))
		if midOperation(gitDir) == "" {
			t.Fatalf("%s: setup left no operation in progress", how)
		}
		_, _, err := snapOf(t, repo, dir, true)
		if !errors.Is(err, ErrMidOperation) {
			t.Errorf("%s: err = %v, want ErrMidOperation", how, err)
		}
	}
}

// The directories a file moved out of are a second set: only real changed paths
// count toward the cap, so four hundred moves between directories (eight hundred
// paths, four hundred directories) are under it, where counting both reached it.
func TestMovedDirectoriesDoNotCountTowardTheCap(t *testing.T) {
	t.Parallel()
	repo, _ := radarRepo(t)
	const n = 400
	for i := 0; i < n; i++ {
		d := filepath.Join(repo, fmt.Sprintf("d%03d", i))
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, d, "f.txt", fmt.Sprintf("file %d\nwith some body\nto be moved\n", i))
	}
	commitAll(t, repo, "many directories")
	dir := filepath.Join(t.TempDir(), "w")
	if err := AddNewBranch(repo, dir, "w"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if err := os.Rename(filepath.Join(dir, fmt.Sprintf("d%03d", i)), filepath.Join(dir, fmt.Sprintf("e%03d", i))); err != nil {
			t.Fatal(err)
		}
	}
	commitAll(t, dir, "move them all")
	snap, _, err := snapOf(t, repo, dir, false)
	if err != nil {
		t.Fatalf("snapshot = %v, want the moves under the cap", err)
	}
	if len(snap.Paths) != 2*n || len(snap.Dirs) != n {
		t.Errorf("%d paths and %d directories, want %d and %d", len(snap.Paths), len(snap.Dirs), 2*n, n)
	}
}

// The status carries the whole id of the commit, of which Head is the start.
func TestStatusHasTheFullCommitId(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	st := StatusOf(repo)
	full := strings.TrimSpace(gitRun(t, repo, "rev-parse", "HEAD"))
	if st.Commit != full || !strings.HasPrefix(full, st.Head) {
		t.Errorf("Commit = %q, Head = %q, want the id %q and its start", st.Commit, st.Head, full)
	}
}

// A base the fallback guessed that has nothing in common with a pane is not
// "nothing to compare": the snapshot says it was unrelated, so the radar can
// tell it from a base that was right.
func TestAGuessedBaseWithNoSharedHistoryIsSaidToBeUnrelated(t *testing.T) {
	t.Parallel()
	origin, _ := radarRepo(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	gitRun(t, t.TempDir(), "clone", "-q", "--bare", origin, bare)
	gitRun(t, bare, "branch", "-m", "main", "trunk")
	orphan := strings.TrimSpace(gitRun(t, bare, "commit-tree", "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "-m", "unrelated"))
	gitRun(t, bare, "update-ref", "refs/heads/main", orphan)
	gitRun(t, bare, "symbolic-ref", "HEAD", "refs/heads/ghost")
	dir := filepath.Join(t.TempDir(), "w")
	gitRun(t, bare, "worktree", "add", "-q", "-b", "w", dir, "trunk")
	editLine(t, dir, "a.txt", 4, "committed in w")
	commitAll(t, dir, "w commits")

	ctx := context.Background()
	base := orphan
	common, _ := CommonDir(dir)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snap, err := Snapshot(ctx, dir, s, base, false)
	if err != nil || !snap.Empty || !snap.Unrelated {
		t.Errorf("snapshot = %+v, %v, want Empty and Unrelated", snap, err)
	}
}

// A bare repository with linked worktrees has no main worktree to name the base.
// It is the branch the bare repository's HEAD names, so committed work in two
// worktrees is compared with it and not read as nothing.
func TestBareRepositoryLayoutHasABase(t *testing.T) {
	t.Parallel()
	origin, _ := radarRepo(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	gitRun(t, t.TempDir(), "clone", "-q", "--bare", origin, bare)
	wt := map[string]string{}
	for _, name := range []string{"wa", "wb"} {
		dir := filepath.Join(t.TempDir(), name)
		gitRun(t, bare, "worktree", "add", "-q", "-b", name, dir, "main")
		wt[name] = dir
	}
	editLine(t, wt["wa"], "a.txt", 5, "from a")
	commitAll(t, wt["wa"], "a commits")
	editLine(t, wt["wb"], "a.txt", 5, "from b")
	commitAll(t, wt["wb"], "b commits")

	ctx := context.Background()
	base := strings.TrimSpace(gitRun(t, bare, "rev-parse", "main"))
	common, err := CommonDir(wt["wa"])
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sa, err := Snapshot(ctx, wt["wa"], s, base, false)
	if err != nil || sa.Empty || sortedPaths(sa.Paths) != "a.txt" {
		t.Fatalf("snapshot of a committed branch = %+v, %v, want a.txt", sa, err)
	}
	sb, err := Snapshot(ctx, wt["wb"], s, base, false)
	if err != nil || sb.Empty {
		t.Fatalf("snapshot of b = %+v, %v", sb, err)
	}
	out, conflict, err := MergeTree(ctx, wt["wa"], s, sa.Commit, sb.Commit)
	if err != nil || !conflict {
		t.Errorf("conflict = %v, err = %v, out %q, want a conflict", conflict, err, out)
	}
}

// In a shallow clone a base that moved on shows no history in common with a
// branch made before it: the commits that would be shared were not fetched.
// That is no answer, and "nothing to compare" given for it would be remembered.
func TestShallowCloneWithNoSharedHistoryIsAnErrorNotEmpty(t *testing.T) {
	t.Parallel()
	origin, _ := radarRepo(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	url := "file:///" + strings.TrimPrefix(filepath.ToSlash(origin), "/")
	if out, err := runGit(t.TempDir(), "clone", "-q", "--depth", "1", url, shallow); err != nil {
		t.Skipf("no shallow clones here: %v %s", err, out)
	}
	wa := filepath.Join(t.TempDir(), "wa")
	if err := AddNewBranch(shallow, wa, "wa"); err != nil {
		t.Fatal(err)
	}
	// The origin moves, and the clone takes only the new tip.
	editLine(t, origin, "a.txt", 3, "moved on")
	commitAll(t, origin, "main moves")
	gitRun(t, shallow, "fetch", "-q", "--depth", "1", "origin", "main")
	gitRun(t, shallow, "reset", "-q", "--hard", "FETCH_HEAD")
	editLine(t, wa, "a.txt", 20, "edited in wa")

	ctx := context.Background()
	base := headOf(ctx, shallow)
	if out, _ := runGit(wa, "merge-base", "HEAD", base); strings.TrimSpace(out) != "" {
		t.Skipf("this git still found a merge base (%s), so the case is not made", strings.TrimSpace(out))
	}
	common, _ := CommonDir(shallow)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snap, err := Snapshot(ctx, wa, s, base, true)
	if !errors.Is(err, ErrShallow) {
		t.Errorf("snapshot = %+v, %v, want ErrShallow", snap, err)
	}
}
