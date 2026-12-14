package vcs

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Each side lists the commits the other does not have, newest first.
func TestCompareBranchesListsWhatEachSideHasAlone(t *testing.T) {
	t.Parallel()
	work, _ := several(t)
	write(t, work, "main.txt", "main\n")
	commitAll(t, work, "main's own")
	res, err := CompareBranches(ctx, work, "main", "other")
	if err != nil {
		t.Fatal(err)
	}
	subjects := func(cs []proto.CommitInfo) (s []string) {
		for _, c := range cs {
			s = append(s, c.Subject)
		}
		return s
	}
	if got := subjects(res.OnlyA); len(got) != 1 || got[0] != "main's own" {
		t.Errorf("only in main: %v", got)
	}
	if got := subjects(res.OnlyB); len(got) != 3 || got[0] != "add three" || got[2] != "add one" {
		t.Errorf("only in other: %v", got)
	}
	if res.MoreA || res.MoreB {
		t.Error("more told")
	}
	if same, err := CompareBranches(ctx, work, "main", "main"); err != nil || len(same.OnlyA)+len(same.OnlyB) != 0 {
		t.Error(same, err)
	}
}

func TestCompareBranchesRefusesWhatIsNotARef(t *testing.T) {
	t.Parallel()
	work, _ := several(t)
	for _, ref := range []string{"--all", "main..other", "missing"} {
		if _, err := CompareBranches(ctx, work, "main", ref); err == nil {
			t.Errorf("%q compared", ref)
		}
	}
}
