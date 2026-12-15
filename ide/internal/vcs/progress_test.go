package vcs

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A rebase that stops says which commit, its step of how many, and Skip
// drops that commit and goes on with the rest.
func TestARebaseThatStopsSaysWhereAndSkipGoesOn(t *testing.T) {
	t.Parallel()
	work, ids := several(t)
	write(t, work, "two.txt", "main's two\n")
	commitAll(t, work, "main's two")
	git(t, work, "switch", "-q", "other")
	if res, err := Integrate(ctx, work, "main", true); err != nil || len(res.Conflicts) != 1 {
		t.Fatal("the rebase did not stop", res, err)
	}
	st := status(t, work)
	want := proto.OperationProgress{Commit: ids[1], Subject: "add two", Step: 2, Total: 3, Left: 1}
	if st.Operation != proto.OperationRebase || st.Progress == nil || *st.Progress != want {
		t.Fatalf("%s %+v", st.Operation, st.Progress)
	}
	if res, err := Skip(ctx, work); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := lastSubjects(t, work, "3"); got != "add three, add one, main's two" {
		t.Errorf("log %s", got)
	}
	if st := status(t, work); st.Operation != "" || st.Progress != nil {
		t.Errorf("%s %+v left", st.Operation, st.Progress)
	}
}

// A cherry-pick of several that stops says which commit and how many are
// left; Skip passes over it.
func TestACherryPickOfSeveralSaysWhereItStopped(t *testing.T) {
	t.Parallel()
	work, ids := several(t)
	write(t, work, "two.txt", "main's two\n")
	commitAll(t, work, "main's two")
	if res, err := CherryPick(ctx, work, ids...); err != nil || len(res.Conflicts) != 1 {
		t.Fatal(res, err)
	}
	st := status(t, work)
	if st.Progress == nil || st.Progress.Commit != ids[1] || st.Progress.Subject != "add two" || st.Progress.Left != 1 {
		t.Fatalf("%+v", st.Progress)
	}
	if res, err := Skip(ctx, work); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := lastSubjects(t, work, "3"); got != "add three, add one, main's two" {
		t.Errorf("log %s", got)
	}
}

// A merge has no commit to skip, and with nothing under way there is nothing.
func TestSkipIsRefusedForAMergeAndForNothing(t *testing.T) {
	t.Parallel()
	work, _ := diverged(t, "ours\n", "theirs\n")
	if _, err := Skip(ctx, work); err == nil {
		t.Error("skipped with nothing under way")
	}
	if res, err := Integrate(ctx, work, "other", false); err != nil || len(res.Conflicts) == 0 {
		t.Fatal(res, err)
	}
	if _, err := Skip(ctx, work); err == nil {
		t.Error("skipped in a merge")
	}
}
