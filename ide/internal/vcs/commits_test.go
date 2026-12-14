package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// several makes three commits on branch "other", each adding a file, and
// returns their ids, oldest first, with the checkout back on main.
func several(t *testing.T) (work string, ids []string) {
	t.Helper()
	work, _ = repos(t)
	git(t, work, "switch", "-q", "-c", "other")
	for _, name := range []string{"one", "two", "three"} {
		write(t, work, name+".txt", name+"\n")
		ids = append(ids, commitAll(t, work, "add "+name))
	}
	git(t, work, "switch", "-q", "main")
	return work, ids
}

func lastSubjects(t *testing.T, dir string, n string) string {
	t.Helper()
	return strings.ReplaceAll(git(t, dir, "log", "-"+n, "--format=%s"), "\n", ", ")
}

// Several commits picked in any order are applied oldest first, and one whose
// changes are here already is passed over.
func TestACherryPickOfSeveralAppliesThemOldestFirst(t *testing.T) {
	t.Parallel()
	work, ids := several(t)
	if _, err := CherryPick(ctx, work, ids[0]); err != nil {
		t.Fatal(err)
	}
	res, err := CherryPick(ctx, work, ids[2], ids[0], ids[1], ids[2])
	if err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := lastSubjects(t, work, "3"); got != "add three, add two, add one" {
		t.Errorf("log %s", got)
	}
	if op := operationOf(t, work); op != "" {
		t.Errorf("%s left under way", op)
	}
}

// A revert of several undoes the newest first, a commit for each.
func TestARevertOfSeveralUndoesTheNewestFirst(t *testing.T) {
	t.Parallel()
	work, ids := several(t)
	git(t, work, "merge", "-q", "--ff-only", "other")
	res, err := RevertCommit(ctx, work, ids[1], ids[2])
	if err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := lastSubjects(t, work, "2"); got != `Revert "add two", Revert "add three"` {
		t.Errorf("log %s", got)
	}
	if fileThere(work, "two.txt") || fileThere(work, "three.txt") || !fileThere(work, "one.txt") {
		t.Error("the wrong files were undone")
	}
}

// A sequence that conflicts stops at that commit, and Continue goes on with
// the rest once it is resolved.
func TestACherryPickOfSeveralStopsAtAConflictAndGoesOn(t *testing.T) {
	t.Parallel()
	work, ids := several(t)
	write(t, work, "two.txt", "main's two\n")
	commitAll(t, work, "main's two")
	res, err := CherryPick(ctx, work, ids...)
	if err != nil || len(res.Conflicts) != 1 || res.Conflicts[0].Path != "two.txt" {
		t.Fatal(res, err)
	}
	if err := Resolve(ctx, work, "two.txt", "theirs"); err != nil {
		t.Fatal(err)
	}
	if res, err := Continue(ctx, work); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := lastSubjects(t, work, "3"); got != "add three, add two, add one" {
		t.Errorf("log %s", got)
	}
}

// None, too many, or a merge commit is refused before anything changes.
func TestACherryPickOfSeveralIsRefusedWhole(t *testing.T) {
	t.Parallel()
	work, ids := several(t)
	git(t, work, "merge", "-q", "--no-ff", "-m", "merge other", "other")
	merge := git(t, work, "rev-parse", "HEAD")
	git(t, work, "reset", "-q", "--hard", "HEAD~1")
	too := make([]string, proto.MaxCommits+1)
	for i := range too {
		too[i] = ids[0]
	}
	for name, commits := range map[string][]string{"none": nil, "too many": too, "a merge": {ids[0], merge}} {
		if _, err := CherryPick(ctx, work, commits...); err == nil {
			t.Errorf("%s was picked", name)
		}
	}
	if got := lastSubjects(t, work, "1"); got != "first" {
		t.Errorf("the branch moved: %s", got)
	}
}

func fileThere(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}
