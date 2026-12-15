package vcs

import (
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A branch is compared with what is already committed on main, not only with
// what is uncommitted.
func TestAConflictingBranchIsSaidBeforeTheMerge(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, "a.txt", "main\n")
	git(t, main, "commit", "-q", "-a", "-m", "main")
	s, err := MergePreview(ctx, side, main)
	if err != nil || !slices.Equal(s.Conflicts, []string{"a.txt"}) {
		t.Fatalf("%+v %v", s.Conflicts, err)
	}
	trees, err := Worktrees(ctx, main, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := Forecast(ctx, main, trees)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !slices.Equal(got[0].Conflicts, []string{"a.txt"}) {
		t.Fatalf("%+v", got)
	}
}

func TestAConflictedMergeCanBeAbandoned(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, "a.txt", "main\n")
	git(t, main, "commit", "-q", "-a", "-m", "main")
	s, _ := MergePreview(ctx, side, main)
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err != nil {
		t.Fatal(err)
	}
	if !status(t, main).Merging {
		t.Fatal("the status does not say a merge is under way")
	}
	if err := Abort(ctx, main); err != nil {
		t.Fatal(err)
	}
	if st := status(t, main); st.Merging || len(st.Changes) != 0 || st.Head != s.IntoCommit {
		t.Fatalf("%+v", st)
	}
	if err := Abort(ctx, main); err == nil {
		t.Fatal("aborted with no merge")
	}
}

// Resolving everything to "ours" leaves nothing changed; the merge must still
// be committable.
func TestAMergeResolvedAllToOursCanBeCommitted(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, "a.txt", "main\n")
	git(t, main, "commit", "-q", "-a", "-m", "main")
	s, _ := MergePreview(ctx, side, main)
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err != nil {
		t.Fatal(err)
	}
	if err := Resolve(ctx, main, "a.txt", "ours"); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, main, nil, "merge side", ""); err != nil {
		t.Fatal(err)
	}
	if st := status(t, main); st.Merging {
		t.Fatal("still merging")
	}
	if _, err := Commit(ctx, main, nil, "empty", ""); err == nil {
		t.Fatal("committed nothing outside a merge")
	}
}

// A merge commit that is refused for leaving a staged file out used to stage
// the chosen files first. They then had to go into the merge, since a merge is
// committed whole and nothing here unstages.
func TestARefusedMergeCommitStagesNothing(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, side, "s.txt", "s\n")
	git(t, side, "add", "s.txt")
	git(t, side, "commit", "-q", "-m", "s")
	write(t, main, "a.txt", "main\n")
	git(t, main, "commit", "-q", "-a", "-m", "main")
	s, _ := MergePreview(ctx, side, main)
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err != nil {
		t.Fatal(err)
	}
	if err := Resolve(ctx, main, "a.txt", "ours"); err != nil {
		t.Fatal(err)
	}
	write(t, main, "old name.txt", "unrelated work\n")
	_, err := Commit(ctx, main, []string{"old name.txt"}, "m", "")
	code(t, err, proto.CodeConflict)
	wantStatus(t, main, "A. s.txt", ".M old name.txt")
}

// Staging a conflicted file marks it resolved, markers and all, which Resolve
// refuses to do.
func TestAConflictedFileIsNotStaged(t *testing.T) {
	t.Parallel()
	work := conflicted(t)
	code(t, Stage(ctx, work, []string{"a.txt"}), proto.CodeConflict)
	if l, _ := Conflicts(ctx, work); len(l.Files) != 2 {
		t.Fatalf("%+v", l)
	}
}

// A second merge while one is under way was blocked as "uncommitted changes",
// which does not say what to do.
func TestAPreviewSaysAMergeIsUnderWay(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, "a.txt", "main\n")
	git(t, main, "commit", "-q", "-a", "-m", "main")
	s, _ := MergePreview(ctx, side, main)
	if _, err := Merge(ctx, side, main, s.Commit, s.IntoCommit, false); err != nil {
		t.Fatal(err)
	}
	p, err := MergePreview(ctx, side, main)
	if err != nil || p.Blocked != "A merge is already under way in main; commit it or abort it first." {
		t.Fatalf("%q %v", p.Blocked, err)
	}
}
