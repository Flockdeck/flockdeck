package vcs

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// branched returns a repository and a second worktree on branch "side" with one
// commit.
func branched(t *testing.T) (main, side string) {
	t.Helper()
	main, _ = repos(t)
	side = filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "a.txt", "side\n")
	git(t, side, "commit", "-q", "-a", "-m", "from the side")
	return main, side
}

func TestMergeTakesOnlyTheCommitsShown(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	s, err := MergePreview(ctx, side, main)
	if err != nil || s.Blocked != "" || s.Commits != 1 || s.Files != 1 || s.Into != "main" || s.Branch != "side" || s.Subject != "from the side" || s.Diff == "" {
		t.Fatalf("%+v %v", s, err)
	}
	write(t, side, "a.txt", "moved\n")
	git(t, side, "commit", "-q", "-a", "-m", "more")
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err == nil {
		t.Fatal("merged after the branch moved")
	}
	s, _ = MergePreview(ctx, side, main)
	write(t, main, "new.txt", "n\n")
	git(t, main, "add", "new.txt")
	if got, _ := MergePreview(ctx, side, main); got.Blocked == "" {
		t.Fatal("not blocked by changes in main")
	}
	git(t, main, "commit", "-q", "-m", "main moved")
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err == nil {
		t.Fatal("merged after main moved")
	}
	s, _ = MergePreview(ctx, side, main)
	res, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false)
	if err != nil || res.Commit == "" || len(res.Conflicts) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := git(t, main, "show", "HEAD:a.txt"); got != "moved" {
		t.Fatalf("merged %q", got)
	}
	if s, _ = MergePreview(ctx, side, main); s.Blocked == "" {
		t.Fatal("nothing to merge is not blocked")
	}
}

// Two devices merge the branch from the same review: the first merges it,
// and the second is told it is already merged, not that it should review
// again, and nothing is merged twice. A move of main alone still asks for a
// new review.
func TestASecondMergeOfOneBranchIsToldItIsIn(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	first, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false)
	if err != nil || first.Commit == "" {
		t.Fatalf("the first merge: %+v %v", first, err)
	}
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err == nil || !strings.Contains(err.Error(), "already merged into main") {
		t.Fatalf("the second merge: %v", err)
	}
	if head := git(t, main, "rev-parse", "HEAD"); head != first.Commit {
		t.Fatalf("main moved on to %s after the second merge", head)
	}

	main, side = branched(t)
	s, _ = MergePreview(ctx, side, main)
	write(t, main, "new.txt", "n\n")
	git(t, main, "add", "new.txt")
	git(t, main, "commit", "-q", "-m", "main moved")
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err == nil || !strings.Contains(err.Error(), "main has new commits since the review") {
		t.Fatalf("after main moved: %v", err)
	}
}

// A merge card shows counts, so its preview leaves out the branch's diff and
// the work not committed yet, which can be half a megabyte over the relay on
// every change while an agent works. Everything else is the full preview's.
func TestASummaryIsThePreviewWithoutItsDiffs(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, side, "b.txt", "not committed yet\n")
	git(t, side, "add", "b.txt")
	full, err := MergePreview(ctx, side, main)
	if err != nil || full.Diff == "" || full.Uncommitted == "" {
		t.Fatalf("%+v %v", full, err)
	}
	sum, err := MergeSummary(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Diff != "" || sum.Uncommitted != "" || len(sum.DiffFiles) != 0 || len(sum.UncommittedFiles) != 0 || sum.DiffFiles == nil || sum.UncommittedFiles == nil {
		t.Errorf("the summary has diffs: %+v", sum)
	}
	full.Diff, full.Uncommitted, full.DiffFiles, full.UncommittedFiles = "", "", sum.DiffFiles, sum.UncommittedFiles
	if !reflect.DeepEqual(sum, full) {
		t.Errorf("summary %+v, preview %+v", sum, full)
	}
}

func TestMergeLeavesAConflictToResolve(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, "a.txt", "main\n")
	git(t, main, "commit", "-q", "-a", "-m", "main")
	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false)
	if err != nil || len(res.Conflicts) != 1 || res.Conflicts[0].Path != "a.txt" {
		t.Fatalf("%+v %v", res, err)
	}
	// The markers name the branch, not the commit it was merged at. Seen in
	// the real Claude test.
	if text := read(t, main, "a.txt"); !strings.Contains(text, ">>>>>>> side\n") || strings.Contains(text, s.Commit) {
		t.Fatalf("markers:\n%s", text)
	}
	// The message is ready, so the merge can be committed without writing one.
	st, err := Status(ctx, "", main)
	if err != nil || !st.Merging || st.MergeMessage != "Merge branch 'side' into main" {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestAResolvedMergeCanBeCommitted(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, "a.txt", "main\n")
	git(t, main, "commit", "-q", "-a", "-m", "main")
	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err != nil {
		t.Fatal(err)
	}
	write(t, main, "a.txt", "both\n")
	if err := Resolve(ctx, main, "a.txt", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, main, []string{"a.txt"}, "merge side", ""); err != nil {
		t.Fatal(err)
	}
	if parents := strings.Fields(git(t, main, "log", "-1", "--format=%P")); len(parents) != 2 {
		t.Fatalf("parents: %v", parents)
	}
}

// The merge takes in the whole branch, so a project in a subfolder of its
// repository is guarded against replacing an ignored file anywhere in it,
// named from the top whatever the repository's diff.relative says.
func TestASubfolderMergeIsBlockedByAnIgnoredFileAtTheTop(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, ".gitignore", ".env\n")
	write(t, main, "sub/x.txt", "x\n")
	git(t, main, "add", "-A")
	git(t, main, "commit", "-q", "-m", "ignore .env")
	git(t, main, "config", "diff.relative", "true")
	write(t, main, ".env", "the only copy\n")
	git(t, side, "merge", "-q", "main")
	write(t, side, ".env", "from the branch\n")
	git(t, side, "add", "-f", ".env")
	git(t, side, "commit", "-q", "-m", "add .env")
	s, err := MergePreview(ctx, filepath.Join(side, "sub"), filepath.Join(main, "sub")+string(filepath.Separator))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Blocked, ".env") {
		t.Errorf("not blocked: %q", s.Blocked)
	}
}

// git takes an ignored file as one it may overwrite. A branch that commits a
// file the project folder has, untracked and ignored, would replace it with
// nothing said and no way back: a .env, say, that a session added with -f.
func TestMergeIsBlockedByAnIgnoredFileItWouldReplace(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, ".gitignore", ".env\n")
	git(t, main, "add", ".gitignore")
	git(t, main, "commit", "-q", "-m", "ignore .env")
	write(t, main, ".env", "the only copy\n")
	git(t, side, "merge", "-q", "main")
	write(t, side, ".env", "from the branch\n")
	git(t, side, "add", "-f", ".env")
	git(t, side, "commit", "-q", "-m", "add .env")
	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Blocked, ".env") {
		t.Errorf("not blocked: %q", s.Blocked)
	}
	_, _ = Merge(ctx, side, main, s.Commit, s.IntoCommit, false)
	if got := read(t, main, ".env"); got != "the only copy\n" {
		t.Fatalf("the ignored file is now %q", got)
	}
}

// A branch whose base has not moved can go in as a fast-forward, which
// keeps the history a line: the preview says so, and the merge then moves
// main to the branch's own commit. Once main has moved, a fast-forward is
// refused and the merge commit is what is left.
func TestABranchOnAnUnmovedBaseCanFastForward(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	s, err := MergeSummary(ctx, side, main)
	if err != nil || !s.FastForward {
		t.Fatalf("%+v %v", s, err)
	}
	res, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, true)
	if err != nil || res.Commit != s.Commit {
		t.Fatalf("fast-forward: %+v %v, want main at %s", res, err, s.Commit)
	}

	write(t, side, "b.txt", "b\n")
	git(t, side, "add", "b.txt")
	git(t, side, "commit", "-q", "-m", "more from the side")
	write(t, main, "c.txt", "c\n")
	git(t, main, "add", "c.txt")
	git(t, main, "commit", "-q", "-m", "main moved")
	s, _ = MergeSummary(ctx, side, main)
	if s.FastForward {
		t.Fatal("a fast-forward is offered after main moved")
	}
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, true); err == nil {
		t.Fatal("fast-forwarded after main moved")
	}
	res, err = Merge(ctx, side, main, s.Commit, s.IntoCommit, false)
	if err != nil || res.Commit == "" || res.Commit == s.Commit {
		t.Fatalf("merge commit: %+v %v", res, err)
	}
	if parents := strings.Fields(git(t, main, "log", "-1", "--format=%P")); len(parents) != 2 {
		t.Fatalf("HEAD has parents %v, want a merge commit", parents)
	}
}

// A summary read before the checks gate can be out of date by the merge: a
// commit made in the project's own checkout meanwhile would otherwise be
// merged into without anyone having reviewed against it.
func TestASummaryIsNotMergedOnceItsCheckoutHasMoved(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	s, err := MergeSummary(ctx, side, main)
	if err != nil || s.Blocked != "" {
		t.Fatalf("%+v %v", s, err)
	}
	write(t, main, "late.txt", "late\n")
	git(t, main, "add", "late.txt")
	git(t, main, "commit", "-q", "-m", "late")
	if _, err := MergeSummarised(ctx, s, main, s.Commit, s.IntoCommit, false); err == nil || !strings.Contains(err.Error(), "review it again") {
		t.Fatalf("merged into a checkout that moved after its summary: %v", err)
	}
	if got := git(t, main, "log", "-1", "--format=%s"); got != "late" {
		t.Errorf("main's last commit is %q, want late: something was merged", got)
	}
}

// The preview reads each checkout's branch in the run that reads its commit.
// A detached HEAD has none, and a file named HEAD is not taken for the
// commit's name.
func TestThePreviewReadsTheBranchWithTheCommit(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, side, "HEAD", "a file\n")
	write(t, main, "HEAD", "a file\n")
	s, err := MergeSummary(ctx, side, main)
	if err != nil || s.Branch != "side" || s.Into != "main" || s.Blocked != "" {
		t.Fatalf("with a file named HEAD: %+v %v", s, err)
	}
	git(t, side, "checkout", "-q", "--detach")
	s, err = MergeSummary(ctx, side, main)
	if err != nil || s.Branch != "" || s.Blocked != "A detached HEAD cannot be merged." {
		t.Fatalf("from a detached HEAD: %+v %v", s, err)
	}
}

// A branch with no commit yet has nothing to merge, and git says so.
func TestThePreviewOfABranchWithNoCommitFails(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	fresh := filepath.Join(t.TempDir(), "fresh")
	git(t, main, "worktree", "add", "-q", "--orphan", "-b", "fresh", fresh)
	if s, err := MergeSummary(ctx, fresh, main); err == nil {
		t.Fatalf("previewed a branch with no commit: %+v", s)
	}
}
