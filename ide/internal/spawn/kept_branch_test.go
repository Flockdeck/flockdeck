package spawn

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// helperOf is the helper id in the team's tree.
func helperOf(t *testing.T, team *Team, id string) proto.Helper {
	t.Helper()
	for _, h := range team.Tree().Helpers {
		if h.SessionID == id {
			return h
		}
	}
	t.Fatalf("no helper %s in %+v", id, team.Tree().Helpers)
	return proto.Helper{}
}

// A helper with a worktree of its own is told with that worktree and its
// branch from the start, so that one that stops without an answer, whose
// session then ends, still has its work found: across a restart too. Once
// it answers, the branch is the one it answered on. A helper in its
// parent's folder has neither: its work is the parent's.
func TestAHelpersWorktreeAndBranchAreKept(t *testing.T) {
	dir := t.TempDir()
	team, _ := newTeam(t, dir, true)
	own, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "own", Worktree: "helper-branch"})
	if err != nil {
		t.Fatal(err)
	}
	// The parent works in the project folder, on its branch.
	parent := lead
	parent.Checkout = "/work/p"
	shared, err := team.Spawn(context.Background(), parent, SpawnArgs{Task: "shared"})
	if err != nil {
		t.Fatal(err)
	}
	if h := helperOf(t, team, own); h.Checkout != "/wt/helper-branch" || h.Branch != "helper-branch" {
		t.Errorf("own worktree: checkout %q, branch %q", h.Checkout, h.Branch)
	}
	if h := helperOf(t, team, shared); h.Checkout != "" || h.Branch != "" {
		t.Errorf("shared folder: checkout %q, branch %q", h.Checkout, h.Branch)
	}

	// The host restarts with the helper unanswered: it is kept, with its work's place.
	again, _ := newTeam(t, dir, true)
	if h := helperOf(t, again, own); h.Finished || h.Checkout != "/wt/helper-branch" || h.Branch != "helper-branch" {
		t.Errorf("after a restart: %+v", h)
	}

	// Answered, the branch is the one git read; the parent's is not the helper's.
	again.checkout.(*fakeCheckout).branch = "renamed"
	finish(again, own, "done")
	finish(again, shared, "done")
	if h := helperOf(t, again, own); !h.Finished || h.Branch != "renamed" {
		t.Errorf("answered: %+v", h)
	}
	if h := helperOf(t, again, shared); !h.Finished || h.Checkout != "" || h.Branch != "" {
		t.Errorf("shared folder, answered: %+v", h)
	}
}
