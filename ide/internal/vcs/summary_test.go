package vcs

import (
	"path/filepath"
	"testing"
)

func TestBranchSummaryListsOnlyTheBranchsCommitsAndFiles(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, main, "main-only.txt", "m\n")
	git(t, main, "add", "main-only.txt")
	git(t, main, "commit", "-q", "-m", "on main")
	write(t, side, "b\u202e.txt", "one\ntwo\n")
	git(t, side, "add", ".")
	git(t, side, "commit", "-q", "-m", "second on the side")
	s, err := BranchSummary(ctx, side, main, 1)
	if err != nil {
		t.Fatal(err)
	}
	if s.Branch != "side" || s.Into != "main" || s.Total != 2 || len(s.Commits) != 1 || s.Commits[0].Subject != "second on the side" {
		t.Fatalf("%+v", s)
	}
	// Files are the branch's own, by the three-dot diff: main's new file is not one.
	got := map[string][2]int{}
	for _, f := range s.Files {
		got[f.Path] = [2]int{f.Added, f.Removed}
	}
	if len(got) != 2 || got["a.txt"] != [2]int{1, 1} || got["b\u202e.txt"] != [2]int{2, 0} {
		t.Fatalf("%+v", s.Files)
	}
}

func TestBranchSummaryOfTheProjectsOwnCheckoutIsEmpty(t *testing.T) {
	t.Parallel()
	main, _ := branched(t)
	s, err := BranchSummary(ctx, main, main, 10)
	if err != nil || s.Total != 0 || len(s.Commits) != 0 || len(s.Files) != 0 {
		t.Fatalf("%+v %v", s, err)
	}
}

// A repository's diff.relative would name the files from a subfolder checkout;
// the summary names them from the top, as the branch diff does.
func TestBranchSummaryNamesFilesFromTheTopWhateverDiffRelativeSays(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	write(t, side, "sub/c.txt", "c\n")
	git(t, side, "add", ".")
	git(t, side, "commit", "-q", "-m", "in sub")
	git(t, side, "config", "diff.relative", "true")
	s, err := BranchSummary(ctx, filepath.Join(side, "sub"), main, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range s.Files {
		if f.Path == "sub/c.txt" {
			return
		}
	}
	t.Fatalf("sub/c.txt is not among %+v", s.Files)
}
