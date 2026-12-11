package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestLineLogListsTheCommitsThatChangedTheLines(t *testing.T) {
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
	work, _ := repos(t)
	for _, p := range []proto.LineLogParams{
		{PathParams: proto.PathParams{Path: "a.txt"}, Start: 0, End: 1},
		{PathParams: proto.PathParams{Path: "a.txt"}, Start: 3, End: 2},
		{PathParams: proto.PathParams{Path: "../a.txt"}, Start: 1, End: 1},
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
