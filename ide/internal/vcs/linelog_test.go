package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestLineLogListsTheCommitsThatChangedTheLines(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "b.txt", "one\ntwo\nthree\n")
	first := commitAll(t, work, "add b")
	write(t, work, "b.txt", "one\ntwo\nTHREE\n")
	commitAll(t, work, "change line 3")
	write(t, work, "b.txt", "one\nTWO\nTHREE\n")
	third := commitAll(t, work, "change line 2")

	got, err := LineLog(ctx, work, proto.LineLogParams{PathParams: proto.PathParams{Path: "b.txt"}, Start: 2, End: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Commits) != 2 || got.Commits[0].ID != third || got.Commits[1].ID != first {
		t.Fatalf("commits %+v", got.Commits)
	}
	if c := got.Commits[0]; c.Subject != "change line 2" || !strings.Contains(c.Diff, "-two") || !strings.Contains(c.Diff, "+TWO") || strings.Contains(c.Diff, "THREE") {
		t.Errorf("newest %q with diff %q", c.Subject, c.Diff)
	}
}

func TestLineLogRefuses(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	for _, p := range []proto.LineLogParams{
		{PathParams: proto.PathParams{Path: "a.txt"}, Start: 0, End: 1},
		{PathParams: proto.PathParams{Path: "a.txt"}, Start: 3, End: 2},
		{PathParams: proto.PathParams{Path: "../a.txt"}, Start: 1, End: 1},
		// An end no file read can reach is refused before anything is done.
		{PathParams: proto.PathParams{Path: "a.txt"}, Start: 1, End: 1 << 60},
	} {
		_, err := LineLog(ctx, work, p)
		code(t, err, proto.CodeInvalid)
	}
	write(t, work, "new.txt", "fresh\n")
	if got, err := LineLog(ctx, work, proto.LineLogParams{PathParams: proto.PathParams{Path: "new.txt"}, Start: 1, End: 1}); err != nil || len(got.Commits) != 0 {
		t.Errorf("an untracked file: %+v, %v", got, err)
	}
}

// As blame, a line history runs no textconv driver or external diff the
// repository names.
func TestLineLogRunsNothingTheRepositoryNames(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	write(t, work, ".gitattributes", "*.txt diff=x\n")
	write(t, work, "b.txt", "one\n")
	commitAll(t, work, "textconv")
	write(t, work, "b.txt", "ONE\n")
	commitAll(t, work, "change")
	git(t, work, "config", "diff.x.textconv", "echo ran >> '"+marker+"'; cat")
	git(t, work, "config", "diff.external", "echo ran >> '"+marker+"'; true")

	if _, err := LineLog(ctx, work, proto.LineLogParams{PathParams: proto.PathParams{Path: "b.txt"}, Start: 1, End: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the line history ran a program the repository names")
	}
}

func TestCommittedLinesPlacesLinesThroughTheUncommittedChanges(t *testing.T) {
	t.Parallel()
	// HEAD a b c d e f; on disk: X added before a, c removed, Y in place of e.
	withContext := "@@ -1,6 +1,6 @@\n+X\n a\n b\n-c\n d\n-e\n+Y\n f\n"
	noContext := "@@ -0,0 +1 @@\n+X\n@@ -3 +3,0 @@\n-c\n@@ -5 +5 @@\n-e\n+Y\n"
	for _, diff := range []string{withContext, noContext} {
		for _, c := range []struct{ start, end, from, to, uncommitted int }{
			{2, 3, 1, 2, 0}, // a b
			{4, 4, 4, 4, 0}, // d, after the removed c
			{1, 1, 0, 0, 1}, // X
			{1, 6, 1, 6, 2}, // all: X and Y have no history
			{5, 5, 0, 0, 1}, // Y
			{6, 6, 6, 6, 0}, // f
		} {
			from, to, n := committedLines(diff, c.start, c.end)
			if from != c.from || to != c.to || n != c.uncommitted {
				t.Errorf("%q lines %d-%d: %d-%d with %d uncommitted, want %d-%d with %d", diff, c.start, c.end, from, to, n, c.from, c.to, c.uncommitted)
			}
		}
	}
	if from, to, n := committedLines("", 3, 4); from != 3 || to != 4 || n != 0 {
		t.Errorf("no changes: %d-%d, %d", from, to, n)
	}
}

func TestLineLogFollowsLinesBelowUncommittedEdits(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "b.txt", "one\ntwo\nthree\n")
	commitAll(t, work, "add b")
	write(t, work, "b.txt", "one\nTWO\nthree\n")
	changed := commitAll(t, work, "change line 2")
	write(t, work, "b.txt", "new\nnewer\none\nTWO\nthree\n")

	got, err := LineLog(ctx, work, proto.LineLogParams{PathParams: proto.PathParams{Path: "b.txt"}, Start: 4, End: 4})
	if err != nil {
		t.Fatal(err)
	}
	if got.Start != 2 || got.End != 2 || got.Uncommitted != 0 || len(got.Commits) != 2 || got.Commits[0].ID != changed {
		t.Errorf("line 4 on disk: %+v", got)
	}
	got, err = LineLog(ctx, work, proto.LineLogParams{PathParams: proto.PathParams{Path: "b.txt"}, Start: 1, End: 2})
	if err != nil || got.Start != 0 || got.Uncommitted != 2 || len(got.Commits) != 0 {
		t.Errorf("only uncommitted lines: %+v, %v", got, err)
	}
}

// A rename not yet committed is followed under the name the last commit has.
func TestLineLogFollowsAnUncommittedRename(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "mv", "old name.txt", "new.txt")
	got, err := LineLog(ctx, work, proto.LineLogParams{PathParams: proto.PathParams{Path: "new.txt"}, Start: 2, End: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got.RenamedFrom != "old name.txt" || got.Start != 2 || len(got.Commits) != 1 || got.Commits[0].Subject != "first" {
		t.Errorf("renamed: %+v", got)
	}
}
