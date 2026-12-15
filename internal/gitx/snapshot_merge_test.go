package gitx

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// What merge-tree makes of two panes' snapshots: which changes meet and
// conflict, and which git carries across.

// An edit on line 5 that is not committed, against a commit on line 6, is the
// spike's adjacent-line case: git's own merge calls it a conflict.
func TestSnapshotsOfAdjacentEditsConflict(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	editLine(t, wt["wa"], "a.txt", 5, "changed by a")
	editLine(t, wt["wb"], "a.txt", 6, "changed by b")
	commitAll(t, wt["wb"], "b edits line 6")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], true, false)
	if !conflict || len(paths) != 1 || paths[0] != "a.txt" {
		t.Errorf("conflict = %v, paths = %v, want a conflict in a.txt", conflict, paths)
	}
}

func TestSnapshotsOfFarApartEditsMergeCleanly(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	editLine(t, wt["wa"], "a.txt", 5, "changed by a")
	editLine(t, wt["wb"], "a.txt", 25, "changed by b")
	commitAll(t, wt["wb"], "b edits line 25")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], true, false)
	if conflict || len(paths) != 0 {
		t.Errorf("conflict = %v, paths = %v, want none", conflict, paths)
	}
}

// One pane renames a file the other edits: git carries the edit across, so it
// is not a textual conflict. Both paths are still in the changed set, which is
// what lets the radar's filter bring the pair to merge-tree at all.
func TestRenameAgainstEditIsClean(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	gitRun(t, wt["wa"], "mv", "b.txt", "d.txt")
	commitAll(t, wt["wa"], "a renames b.txt")
	editLine(t, wt["wb"], "b.txt", 3, "edited by b")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], false, true)
	if conflict || len(paths) != 0 {
		t.Errorf("conflict = %v, paths = %v, want a clean merge", conflict, paths)
	}

	ctx := context.Background()
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snap, err := Snapshot(ctx, wt["wa"], s, headOf(ctx, repo), false)
	if err != nil {
		t.Fatal(err)
	}
	got := append([]string{}, snap.Paths...)
	sort.Strings(got)
	if strings.Join(got, ",") != "b.txt,d.txt" {
		t.Errorf("paths of a rename = %v, want both b.txt and d.txt", got)
	}
}

func TestDeleteAgainstEditConflicts(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	gitRun(t, wt["wa"], "rm", "-q", "b.txt")
	commitAll(t, wt["wa"], "a deletes b.txt")
	editLine(t, wt["wb"], "b.txt", 3, "edited by b")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], false, true)
	if !conflict || len(paths) != 1 || paths[0] != "b.txt" {
		t.Errorf("conflict = %v, paths = %v, want a conflict in b.txt", conflict, paths)
	}
}

// Two new files at one path are in no commit and in no index, and still meet.
func TestUntrackedAgainstUntrackedAtOnePathConflicts(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	write(t, wt["wa"], "notes.txt", "written by a\n")
	write(t, wt["wb"], "notes.txt", "written by b\n")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], true, true)
	if !conflict || len(paths) != 1 || paths[0] != "notes.txt" {
		t.Errorf("conflict = %v, paths = %v, want a conflict in notes.txt", conflict, paths)
	}
}

func TestBinaryFileEditedOnBothSidesConflicts(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	write(t, wt["wa"], "bin.dat", "\x00\x01\x02 from a\x00\n")
	write(t, wt["wb"], "bin.dat", "\x00\x01\x02 from b\x00\n")
	commitAll(t, wt["wb"], "b changes the binary")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], true, false)
	if !conflict || len(paths) != 1 || paths[0] != "bin.dat" {
		t.Errorf("conflict = %v, paths = %v, want a conflict in bin.dat", conflict, paths)
	}
}

// merge-tree names a file that conflicts with a directory as foo~<commit>.
func TestDirectoryAgainstFileConflicts(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	write(t, wt["wa"], "foo", "a file\n")
	commitAll(t, wt["wa"], "a adds file foo")
	if err := os.Mkdir(filepath.Join(wt["wb"], "foo"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, wt["wb"], "foo/bar", "in a directory\n")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], false, true)
	if !conflict || len(paths) != 1 || !strings.HasPrefix(paths[0], "foo") {
		t.Errorf("conflict = %v, paths = %v, want a conflict naming foo", conflict, paths)
	}
}

// Two panes rename one file to two names.
func TestRenameAgainstRenameConflicts(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	gitRun(t, wt["wa"], "mv", "b.txt", "one.txt")
	commitAll(t, wt["wa"], "a renames")
	gitRun(t, wt["wb"], "mv", "b.txt", "two.txt")
	commitAll(t, wt["wb"], "b renames")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], false, false)
	if !conflict || len(paths) == 0 {
		t.Errorf("conflict = %v, paths = %v, want a rename/rename conflict", conflict, paths)
	}
}

// One pane moves a directory and the other edits a file in it: git carries the
// edit across, and both panes name the file, so the pair reaches merge-tree.
func TestDirectoryRenameAgainstEditInItIsClean(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	if err := os.MkdirAll(filepath.Join(wt["wa"], "old"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, wt["wa"], "old/x.txt", "1\n2\n3\n4\n5\n")
	commitAll(t, wt["wa"], "a adds old/")
	gitRun(t, wt["wb"], "merge", "-q", "wa")
	gitRun(t, wt["wa"], "mv", "old", "new")
	commitAll(t, wt["wa"], "a renames the directory")
	editLine(t, wt["wb"], "old/x.txt", 3, "edited by b")

	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], false, true)
	if conflict {
		t.Errorf("a directory rename against an edit in it conflicted: %v", paths)
	}
}

// A directory renamed whole by one pane while another adds a file to the old
// one: git moves the file or stops on it ("file location"), and no path is in
// both sets. The old directory is in the renaming pane's set, so they meet.
func TestAFileAddedToARenamedDirectoryMeets(t *testing.T) {
	t.Parallel()
	repo, _ := radarRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "d", "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "d/x.txt", "1\n2\n3\n")
	write(t, repo, "d/sub/y.txt", "1\n2\n3\n")
	commitAll(t, repo, "main adds d/")
	wt := map[string]string{}
	for _, name := range []string{"wa", "wb"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := AddNewBranch(repo, dir, name); err != nil {
			t.Fatal(err)
		}
		wt[name] = dir
	}
	gitRun(t, wt["wa"], "mv", "d", "e")
	commitAll(t, wt["wa"], "a renames d/ to e/")
	write(t, wt["wb"], "d/new.txt", "added by b\n")
	write(t, wt["wb"], "d/sub/new2.txt", "added by b\n")

	ctx := context.Background()
	sa, s, err := snapOf(t, repo, wt["wa"], false)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := Snapshot(ctx, wt["wb"], s, headOf(ctx, repo), true)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, p := range sa.Dirs {
		have[p] = true
	}
	if !have["d"] || !have["d/sub"] {
		t.Errorf("a's directories %v lack the old directories d and d/sub (paths %v)", sa.Dirs, sa.Paths)
	}
	// A path under a directory in the other set is what the radar's filter looks for.
	under := false
	for _, p := range sb.Paths {
		for d := range have {
			if strings.HasPrefix(p, d+"/") {
				under = true
			}
		}
	}
	if !under {
		t.Errorf("b's paths %v are under none of a's directories %v", sb.Paths, sa.Dirs)
	}
	_, conflict, err := MergeTree(ctx, repo, s, sa.Commit, sb.Commit)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("git says conflict = %v", conflict)
}

func TestPathsWithSpacesAndNonASCIINamesSurvive(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa", "wb")
	name := "my notes é.txt"
	write(t, wt["wa"], name, "from a\n")
	write(t, wt["wb"], name, "from b\n")
	paths, conflict := predicted(t, repo, wt["wa"], wt["wb"], true, true)
	if !conflict || len(paths) != 1 || paths[0] != name {
		t.Errorf("conflict = %v, paths = %q, want %q", conflict, paths, name)
	}
}

// Two panes that move a submodule to different commits meet at its path, and
// merge-tree decides: the radar no longer leaves the gitlink out.
func TestTwoSubmoduleBumpsMeetAndConflict(t *testing.T) {
	t.Parallel()
	repo, _ := radarRepo(t)
	inner := newRepo(t)
	gitRun(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", inner, "vendor")
	gitRun(t, repo, "commit", "-m", "add submodule")
	wt := map[string]string{}
	for _, name := range []string{"wa", "wb"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := AddNewBranch(repo, dir, name); err != nil {
			t.Fatal(err)
		}
		wt[name] = dir
	}
	// Two commits of the submodule's own, neither in the other's history.
	write(t, inner, "one.txt", "1\n")
	commitAll(t, inner, "one")
	one := strings.TrimSpace(gitRun(t, inner, "rev-parse", "HEAD"))
	gitRun(t, inner, "reset", "-q", "--hard", "HEAD~1")
	write(t, inner, "two.txt", "2\n")
	commitAll(t, inner, "two")
	two := strings.TrimSpace(gitRun(t, inner, "rev-parse", "HEAD"))
	for name, id := range map[string]string{"wa": one, "wb": two} {
		gitRun(t, wt[name], "update-index", "--cacheinfo", "160000,"+id+",vendor")
		gitRun(t, wt[name], "commit", "-q", "-m", name+" bumps vendor")
	}
	ctx := context.Background()
	sa, s, err := snapOf(t, repo, wt["wa"], false)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := Snapshot(ctx, wt["wb"], s, headOf(ctx, repo), false)
	if err != nil {
		t.Fatal(err)
	}
	if sortedPaths(sa.Paths) != "vendor" || sortedPaths(sb.Paths) != "vendor" {
		t.Fatalf("paths = %v and %v, want the submodule path in each", sa.Paths, sb.Paths)
	}
	out, conflict, err := MergeTree(ctx, repo, s, sa.Commit, sb.Commit)
	if err != nil {
		t.Fatal(err)
	}
	if !conflict || !strings.Contains(out, "vendor") {
		t.Errorf("merge-tree: conflict = %v, %q, want a conflict at vendor", conflict, out)
	}
}

// What merge-tree says of two submodule bumps where one commit is a descendant of
// the other (they could be combined), with the submodule not checked out in the
// panes' worktrees and with it checked out.
func TestSubmoduleBumpsThatCouldBeCombined(t *testing.T) {
	t.Parallel()
	repo, _ := radarRepo(t)
	inner := newRepo(t)
	gitRun(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", inner, "vendor")
	gitRun(t, repo, "commit", "-m", "add submodule")
	write(t, inner, "one.txt", "1\n")
	commitAll(t, inner, "one")
	one := strings.TrimSpace(gitRun(t, inner, "rev-parse", "HEAD"))
	write(t, inner, "two.txt", "2\n")
	commitAll(t, inner, "two")
	two := strings.TrimSpace(gitRun(t, inner, "rev-parse", "HEAD"))
	ctx := context.Background()

	run := func(name string, checkedOut bool) bool {
		wt := map[string]string{}
		for _, n := range []string{"wa" + name, "wb" + name} {
			dir := filepath.Join(t.TempDir(), n)
			if err := AddNewBranch(repo, dir, n); err != nil {
				t.Fatal(err)
			}
			wt[n] = dir
			if checkedOut {
				gitRun(t, dir, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "-q")
			}
		}
		for n, id := range map[string]string{"wa" + name: one, "wb" + name: two} {
			if checkedOut {
				gitRun(t, filepath.Join(wt[n], "vendor"), "fetch", "-q", inner, "+refs/heads/*:refs/remotes/inner/*")
				gitRun(t, filepath.Join(wt[n], "vendor"), "checkout", "-q", id)
				gitRun(t, wt[n], "add", "vendor")
			} else {
				gitRun(t, wt[n], "update-index", "--cacheinfo", "160000,"+id+",vendor")
			}
			gitRun(t, wt[n], "commit", "-q", "-m", n+" bumps vendor")
		}
		sa, s, err := snapOf(t, repo, wt["wa"+name], false)
		if err != nil {
			t.Fatal(err)
		}
		sb, err := Snapshot(ctx, wt["wb"+name], s, headOf(ctx, repo), false)
		if err != nil {
			t.Fatal(err)
		}
		_, conflict, err := MergeTree(ctx, wt["wa"+name], s, sa.Commit, sb.Commit)
		if err != nil {
			t.Fatal(err)
		}
		return conflict
	}
	notOut := run("n", false)
	out := run("c", true)
	t.Logf("fast-forwardable submodule bumps: not checked out conflict = %v, checked out conflict = %v", notOut, out)
	if !out {
	} else {
		t.Error("a checked-out, fast-forwardable pair gave a conflict")
	}
	if !notOut {
		t.Error("the not-checked-out pair gave no conflict, which the docs say it does")
	}
}

// merge-tree exits 1 for a commit it cannot find as well as for a conflict, and
// something else for a directory that is no repository. Neither is a conflict.
func TestMergeTreeErrorsAreNotConflicts(t *testing.T) {
	t.Parallel()
	repo, wt := radarRepo(t, "wa")
	common, _ := CommonDir(repo)
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	head := strings.TrimSpace(gitRun(t, wt["wa"], "rev-parse", "HEAD"))
	if _, conflict, err := MergeTree(context.Background(), repo, s, head, "no-such-commit"); err == nil || conflict {
		t.Errorf("a commit that is not there: conflict = %v, err = %v, want an error", conflict, err)
	}
	if _, conflict, err := MergeTree(context.Background(), t.TempDir(), s, head, head); err == nil || conflict {
		t.Errorf("a directory that is no repository: conflict = %v, err = %v, want an error", conflict, err)
	}
	if !startsWithTreeID(strings.Repeat("a", 40)+"\x00x\x00") || startsWithTreeID("fatal: nope\n") || startsWithTreeID(strings.Repeat("g", 40)+"\x00") {
		t.Error("startsWithTreeID does not tell a tree id from other output")
	}
}

// predicted snapshots two checkouts and merges them, the way the radar does.
func predicted(t *testing.T, repo, a, b string, aDirty, bDirty bool) (paths []string, conflict bool) {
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
	base := headOf(ctx, repo)
	sa, err := Snapshot(ctx, a, s, base, aDirty)
	if err != nil {
		t.Fatalf("snapshot of %s: %v", a, err)
	}
	sb, err := Snapshot(ctx, b, s, base, bDirty)
	if err != nil {
		t.Fatalf("snapshot of %s: %v", b, err)
	}
	if sa.Empty || sb.Empty {
		t.Fatalf("a snapshot was empty: %+v %+v", sa, sb)
	}
	out, conflict, err := MergeTree(ctx, repo, s, sa.Commit, sb.Commit)
	if err != nil {
		t.Fatalf("merge-tree: %v", err)
	}
	// The tree id, then the conflicted names.
	fields := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	if len(fields) == 0 || len(fields[0]) < 40 {
		t.Fatalf("merge-tree said %q, which does not start with a tree id", out)
	}
	for _, f := range fields[1:] {
		if f != "" {
			paths = append(paths, f)
		}
	}
	sort.Strings(paths)
	return paths, conflict
}

// skipWithoutMergeTree skips a test on a git older than 2.38, which has no
// merge-tree --write-tree.
func skipWithoutMergeTree(t testing.TB) {
	t.Helper()
	if !gitAvailable() {
		t.Skip("git is not installed")
	}
	out, err := exec.Command("git", "version").Output()
	if err != nil {
		t.Skipf("git version: %v", err)
	}
	var major, minor int
	if _, err := fmt.Sscanf(strings.TrimPrefix(strings.TrimSpace(string(out)), "git version "), "%d.%d", &major, &minor); err != nil {
		t.Skipf("git version %q: %v", out, err)
	}
	if major < 2 || major == 2 && minor < 38 {
		t.Skipf("merge-tree --write-tree needs git 2.38, this is %d.%d", major, minor)
	}
}
