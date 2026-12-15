package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// diverged returns a checkout on main and a branch "other" that changed a.txt
// to theirs, with main changing it to ours when ours is not empty.
func diverged(t *testing.T, ours, theirs string) (work, otherTip string) {
	t.Helper()
	work, _ = repos(t)
	git(t, work, "switch", "-q", "-c", "other")
	write(t, work, "a.txt", theirs)
	write(t, work, "b.txt", "from other\n")
	otherTip = commitAll(t, work, "other's change")
	git(t, work, "switch", "-q", "main")
	if ours != "" {
		write(t, work, "a.txt", ours)
		commitAll(t, work, "main's change")
	}
	return work, otherTip
}

func operationOf(t *testing.T, dir string) proto.Operation {
	t.Helper()
	return status(t, dir).Operation
}

// A commit from the log is applied as a new commit. One whose changes are here
// already fails with nothing left under way.
func TestACherryPickAppliesOneCommit(t *testing.T) {
	t.Parallel()
	work, tip := diverged(t, "", "theirs\n")
	res, err := CherryPick(ctx, work, tip)
	if err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if read(t, work, "a.txt") != "theirs\n" || git(t, work, "log", "-1", "--format=%s") != "other's change" {
		t.Fatal("the commit was not applied")
	}
	if _, err := CherryPick(ctx, work, tip); err == nil {
		t.Error("picked a commit whose changes are here")
	}
	if op := operationOf(t, work); op != "" {
		t.Errorf("%s left under way", op)
	}
}

// A cherry-pick that conflicts stops with its files for the conflict view, is
// committed whole once they are resolved, and refuses another operation until
// then.
func TestAConflictedCherryPickIsResolvedAndCommitted(t *testing.T) {
	t.Parallel()
	work, tip := diverged(t, "ours\n", "theirs\n")
	res, err := CherryPick(ctx, work, tip)
	if err != nil || len(res.Conflicts) != 1 || res.Conflicts[0].Path != "a.txt" {
		t.Fatal(res, err)
	}
	st := status(t, work)
	if st.Operation != proto.OperationCherryPick || st.Merging || st.MergeMessage != "other's change" {
		t.Fatalf("%+v", st)
	}
	if _, err := Integrate(ctx, work, "other", false); err == nil {
		t.Error("a merge started while a cherry-pick was under way")
	}
	if err := Resolve(ctx, work, "a.txt", "theirs"); err != nil {
		t.Fatal(err)
	}
	code(t, func() error { _, err := Commit(ctx, work, []string{"a.txt"}, "picked", ""); return err }(), proto.CodeConflict)
	if _, err := Commit(ctx, work, []string{"a.txt", "b.txt"}, "picked", ""); err != nil {
		t.Fatal(err)
	}
	if op := operationOf(t, work); op != "" || git(t, work, "show", "HEAD:b.txt") != "from other" {
		t.Errorf("after the commit: %q under way", op)
	}
}

// A merge of a branch into the checkout's branch, and a rebase onto it, which
// replays the checkout's commits on top of the branch.
func TestABranchIsMergedOrRebasedOnto(t *testing.T) {
	t.Parallel()
	work, tip := diverged(t, "", "theirs\n")
	write(t, work, "c.txt", "main only\n")
	commitAll(t, work, "main's own")
	if res, err := Integrate(ctx, work, "other", true); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if parent := git(t, work, "rev-parse", "HEAD^"); parent != tip {
		t.Errorf("rebased onto %s, want %s", parent, tip)
	}
	code(t, func() error { _, err := Integrate(ctx, work, "main", false); return err }(), proto.CodeInvalid)

	work, tip = diverged(t, "", "theirs\n")
	write(t, work, "c.txt", "main only\n")
	commitAll(t, work, "main's own")
	if res, err := Integrate(ctx, work, "other", false); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if parents := git(t, work, "log", "-1", "--format=%P"); parents != git(t, work, "rev-parse", "HEAD^1")+" "+tip {
		t.Errorf("merge commit parents %q", parents)
	}
}

// A rebase that conflicts stops; it is not committed through the commit box
// but continued once resolved, and an abort puts the branch back.
func TestAConflictedRebaseIsContinuedOrAborted(t *testing.T) {
	t.Parallel()
	work, _ := diverged(t, "ours\n", "theirs\n")
	before := git(t, work, "rev-parse", "HEAD")
	res, err := Integrate(ctx, work, "other", true)
	if err != nil || len(res.Conflicts) != 1 {
		t.Fatal(res, err)
	}
	if op := operationOf(t, work); op != proto.OperationRebase {
		t.Fatalf("under way: %q", op)
	}
	if err := Abort(ctx, work); err != nil {
		t.Fatal(err)
	}
	if head := git(t, work, "rev-parse", "HEAD"); head != before || operationOf(t, work) != "" {
		t.Fatalf("after the abort HEAD is %s, want %s", head, before)
	}
	code(t, Abort(ctx, work), proto.CodeConflict)

	if _, err := Integrate(ctx, work, "other", true); err != nil {
		t.Fatal(err)
	}
	code(t, func() error { _, err := Continue(ctx, work); return err }(), proto.CodeConflict)
	write(t, work, "a.txt", "both\n")
	if err := Resolve(ctx, work, "a.txt", ""); err != nil {
		t.Fatal(err)
	}
	code(t, func() error { _, err := Commit(ctx, work, []string{"a.txt"}, "x", ""); return err }(), proto.CodeConflict)
	if res, err := Continue(ctx, work); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if st := status(t, work); st.Operation != "" || st.Checkout.Branch != "main" || read(t, work, "a.txt") != "both\n" {
		t.Errorf("%+v", st)
	}
}

// Nothing that writes the working tree runs, or runs a clean filter the
// repository's own configuration names, as comparing the tree with the index
// would.
func TestNothingThatWritesFilesRunsTheRepositorysCleanFilter(t *testing.T) {
	t.Parallel()
	work, tip := diverged(t, "", "theirs\n")
	write(t, work, ".gitattributes", "*.txt filter=x\n")
	commitAll(t, work, "attributes")
	write(t, work, "d.txt", "aside\n")
	git(t, work, "stash", "push", "-q", "--include-untracked")
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	git(t, work, "config", "filter.x.clean", "echo ran >> '"+marker+"'; cat")
	write(t, work, "a.txt", "changed\n")
	os.Remove(marker)
	stashes, err := Stashes(ctx, work)
	if err != nil || len(stashes.Stashes) == 0 {
		t.Fatalf("stashes %+v, %v", stashes.Stashes, err)
	}
	stashID := stashes.Stashes[0].ID
	for what, err := range map[string]error{
		"switch":      Switch(ctx, work, "other", false),
		"switch -c":   CreateBranch(ctx, work, "new", tip, true),
		"cherry-pick": func() error { _, err := CherryPick(ctx, work, tip); return err }(),
		"merge":       func() error { _, err := Integrate(ctx, work, "other", false); return err }(),
		"stash":       Stash(ctx, work, "", false, nil),
		"unstash":     func() error { _, err := Unstash(ctx, work, stashID, true); return err }(),
		"abort":       Abort(ctx, work),
		"continue":    func() error { _, err := Continue(ctx, work); return err }(),
	} {
		if err == nil {
			t.Errorf("%s ran", what)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the clean filter ran")
	}
}

// A smudge filter or a merge driver runs only as git writes or merges files,
// which a status read lets through. Checking out, merging in and merging a
// checkout are refused while the repository's own config names one.
func TestASmudgeFilterOrMergeDriverStopsWhatWritesFiles(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"filter.x.smudge", "merge.x.driver"} {
		work, _ := diverged(t, "", "theirs\n")
		git(t, work, "config", key, "cat")
		code(t, Switch(ctx, work, "other", false), proto.CodeGit)
		code(t, func() error { _, err := Integrate(ctx, work, "other", false); return err }(), proto.CodeGit)
		code(t, func() error { _, err := MergePreview(ctx, work, work); return err }(), proto.CodeGit)
		if st := status(t, work); st.Checkout.Branch != "main" {
			t.Errorf("%s: on %q", key, st.Checkout.Branch)
		}
	}
}

// A conflict block holds what both sides started from, between ||||||| and
// =======, for the conflict view to show beside them.
func TestAConflictBlockHoldsWhatBothSidesStartedFrom(t *testing.T) {
	t.Parallel()
	work, _ := diverged(t, "ours\n", "theirs\n")
	before := git(t, work, "show", "HEAD~1:a.txt")
	if res, err := Integrate(ctx, work, "other", false); err != nil || len(res.Conflicts) != 1 {
		t.Fatal(res, err)
	}
	text := read(t, work, "a.txt")
	if !strings.Contains(text, "ours\n|||||||") || !strings.Contains(text, "\n"+before+"\n=======\ntheirs\n") {
		t.Errorf("no common ancestor in the block:\n%s", text)
	}
}

// Reverting a hunk or a file, and taking one side of a conflict, write the
// file, so a smudge filter the repository names stops them as it stops a
// checkout. Staging a hunk writes no file and goes ahead.
func TestASmudgeFilterStopsEveryOtherWriteOfAFile(t *testing.T) {
	t.Parallel()
	work, _ := diverged(t, "ours\n", "theirs\n")
	if res, err := Integrate(ctx, work, "other", false); err != nil || len(res.Conflicts) != 1 {
		t.Fatal(res, err)
	}
	git(t, work, "config", "filter.x.smudge", "cat")
	code(t, Resolve(ctx, work, "a.txt", "theirs"), proto.CodeGit)
	if err := Abort(ctx, work); err == nil {
		t.Fatal("aborted with a smudge filter named")
	}
	git(t, work, "config", "--unset", "filter.x.smudge")
	if err := Abort(ctx, work); err != nil {
		t.Fatal(err)
	}

	twoHunks(t, work, "f.txt")
	git(t, work, "config", "filter.x.smudge", "cat")
	code(t, hunk(t, work, "f.txt", proto.HunkRevert, Unstaged, 0), proto.CodeGit)
	code(t, Revert(ctx, work, []string{"f.txt"}), proto.CodeGit)
	if err := hunk(t, work, "f.txt", proto.HunkStage, Unstaged, 0); err != nil {
		t.Errorf("staging a hunk was refused: %v", err)
	}
	if !strings.Contains(read(t, work, "f.txt"), "LAST") {
		t.Error("the file was written")
	}
}

// A tag named like the branch comes before it in git's reading of a bare
// name, so integrate names the branch in full: the merge and the rebase take
// the branch, not an agent-made tag.
func TestIntegrateTakesTheBranchNotATagOfItsName(t *testing.T) {
	t.Parallel()
	for _, rebase := range []bool{false, true} {
		work, tip := diverged(t, "", "theirs\n")
		git(t, work, "tag", "other", "HEAD")
		if _, err := Integrate(ctx, work, "other", rebase); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(git(t, work, "rev-list", "HEAD"), tip) {
			t.Errorf("rebase %v: the branch's commit %s is not in HEAD", rebase, tip)
		}
	}
}
