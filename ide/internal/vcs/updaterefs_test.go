package vcs

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A repository can set rebase.updateRefs, which makes git move every other
// local branch that points into the commits being rebased. A copy of a branch
// kept before rebasing it would be rewritten with it, so no rebase Flockdeck
// starts lets the repository turn that on.
func TestARebaseFromARowLeavesOtherBranchesWhereTheyAre(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "one.txt", "1\n")
	commitAll(t, path, "one")
	write(t, path, "two.txt", "2\n")
	tip := commitAll(t, path, "two")
	git(t, path, "branch", "tipcopy")
	git(t, path, "branch", "backup", "HEAD~1")
	backup := git(t, path, "rev-parse", "backup")
	write(t, work, "main.txt", "m\n")
	commitAll(t, work, "main moves on")
	git(t, work, "config", "rebase.updateRefs", "true")

	if res, err := Integrate(ctx, path, "main", true); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := git(t, work, "rev-parse", "tipcopy"); got != tip {
		t.Errorf("tipcopy moved to %s", got)
	}
	if got := git(t, work, "rev-parse", "backup"); got != backup {
		t.Errorf("backup moved to %s", got)
	}
}

func TestAnInteractiveRebaseLeavesOtherBranchesWhereTheyAre(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	onto, c := fiveCommits(t, work)
	git(t, work, "branch", "backup", c[2])
	git(t, work, "config", "rebase.updateRefs", "true")
	res, err := rebase(work, onto, c[4],
		step(c[0], proto.RebaseReword, "one, reworded"),
		step(c[1], proto.RebasePick),
		step(c[2], proto.RebasePick),
		step(c[3], proto.RebasePick),
		step(c[4], proto.RebasePick),
	)
	if err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := git(t, work, "rev-parse", "backup"); got != c[2] {
		t.Errorf("backup moved to %s", got)
	}
}
