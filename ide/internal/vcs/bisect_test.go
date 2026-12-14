package vcs

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A bisect between a good and a bad commit is marked by hand until it names
// the first bad commit, and ends back where it started. Continue refuses it,
// and it is not taken for a rebase.
func TestABisectFindsTheFirstBadCommit(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	good := git(t, work, "rev-parse", "HEAD")
	var ids []string
	for i := 1; i <= 6; i++ {
		v := "fine\n"
		if i >= 4 {
			v = "broken\n"
		}
		write(t, work, "a.txt", v+strconv.Itoa(i)+"\n")
		ids = append(ids, commitAll(t, work, "step "+strconv.Itoa(i)))
	}
	st, err := BisectStart(ctx, work, "", good)
	if err != nil || !st.Active || st.Bad != ids[5] || len(st.Good) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	if operation(ctx, work) != proto.OperationBisect {
		t.Fatal("the bisect is not the operation under way")
	}
	_, err = Continue(ctx, work)
	code(t, err, proto.CodeConflict)
	_, err = BisectStart(ctx, work, "", good)
	code(t, err, proto.CodeConflict)
	for range 10 {
		if st.FirstBad != "" {
			break
		}
		mark := proto.BisectGood
		if read(t, work, "a.txt")[:6] == "broken" {
			mark = proto.BisectBad
		}
		if st, err = BisectMarkCurrent(ctx, work, mark); err != nil {
			t.Fatal(err)
		}
	}
	if st.FirstBad != ids[3] {
		t.Fatalf("found %s, want %s", st.FirstBad, ids[3])
	}
	if err := Abort(ctx, work); err != nil {
		t.Fatal(err)
	}
	if st, _ := BisectStateOf(ctx, work); st.Active || git(t, work, "rev-parse", "HEAD") != ids[5] || git(t, work, "branch", "--show-current") != "main" {
		t.Fatal("the bisect did not end where it started")
	}
}

// Starting is refused for refs that cannot be, a good commit after the bad
// one, or another operation under way; marking with no bisect, or with terms
// the repository wrote, is refused too.
func TestABisectIsRefused(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	first := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "two\n")
	commitAll(t, work, "two")
	for _, good := range []string{"", "a\nb", "--output=x"} {
		if _, err := BisectStart(ctx, work, "", good); err == nil {
			t.Errorf("started with good %q", good)
		}
	}
	_, err := BisectStart(ctx, work, first, "HEAD")
	code(t, err, proto.CodeInvalid)
	_, err = BisectMarkCurrent(ctx, work, proto.BisectGood)
	code(t, err, proto.CodeConflict)

	if _, err := BisectStart(ctx, work, "", first); err != nil {
		t.Fatal(err)
	}
	_, err = BisectMarkCurrent(ctx, work, "run")
	code(t, err, proto.CodeInvalid)
	terms := filepath.Join(work, ".git", "BISECT_TERMS")
	if err := os.WriteFile(terms, []byte("run\nok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := BisectStateOf(ctx, work)
	if err != nil || len(st.Terms) != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	_, err = BisectMarkCurrent(ctx, work, proto.BisectGood)
	code(t, err, proto.CodeConflict)
	if err := os.WriteFile(terms, []byte("bad\ngood\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Abort(ctx, work); err != nil {
		t.Fatal(err)
	}
}

// Ending a bisect never hands git the text of BISECT_START: "-f" there is
// refused, and the changes in the working tree stay.
func TestEndingABisectDoesNotTakeItsStartPointOnTrust(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	first := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "two\n")
	commitAll(t, work, "two")
	if _, err := BisectStart(ctx, work, "", first); err != nil {
		t.Fatal(err)
	}
	start := filepath.Join(work, ".git", "BISECT_START")
	if err := os.WriteFile(start, []byte("-f\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, work, "a.txt", "unsaved work\n")
	code(t, Abort(ctx, work), proto.CodeConflict)
	if read(t, work, "a.txt") != "unsaved work\n" {
		t.Fatal("ending the bisect threw away a change")
	}
	// A commit id there is resolved and gone back to.
	if err := os.WriteFile(start, []byte(first+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "checkout", "--", "a.txt")
	if err := Abort(ctx, work); err != nil || git(t, work, "rev-parse", "HEAD") != first {
		t.Fatal("the bisect did not go back to its start commit", err)
	}
}

// A commit made while a bisect is under way takes the files chosen, as any
// commit does; only a merge, cherry-pick or revert is committed whole.
func TestACommitDuringABisectTakesOnlyTheFilesChosen(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	first := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "two\n")
	commitAll(t, work, "two")
	if _, err := BisectStart(ctx, work, "", first); err != nil {
		t.Fatal(err)
	}
	write(t, work, "a.txt", "fix\n")
	write(t, work, "old name.txt", "staged, not chosen\n")
	git(t, work, "add", "old name.txt")
	if _, err := Commit(ctx, work, []string{"a.txt"}, "a fix to test", ""); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "diff", "--name-only", "HEAD~1", "HEAD"); got != "a.txt" {
		t.Fatalf("the commit has %q", got)
	}
}
