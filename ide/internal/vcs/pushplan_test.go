package vcs

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

func planOf(t *testing.T, dir string) proto.PushPlan {
	t.Helper()
	p, err := PlanPush(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func commitIDs(commits []proto.CommitInfo) []string {
	out := []string{}
	for _, c := range commits {
		out = append(out, c.ID)
	}
	return out
}

// The plan lists what a push sends; after an amend it lists what the push
// replaces too, which only a push with the lease it gives does.
func TestAPushPlanNamesWhatGoesAndWhatAnAmendReplaces(t *testing.T) {
	t.Parallel()
	work, remote := repos(t)
	write(t, work, "b.txt", "b\n")
	one := commitAll(t, work, "one")
	write(t, work, "c.txt", "c\n")
	two := commitAll(t, work, "two")
	p := planOf(t, work)
	if p.Branch != "main" || p.Remote != "origin" || p.Target != "main" || p.NewBranch || p.Lease != "" || len(p.Replaced) != 0 {
		t.Fatalf("plan %+v", p)
	}
	if got := commitIDs(p.Commits); len(got) != 2 || got[0] != two || got[1] != one {
		t.Fatalf("commits %v", got)
	}
	if _, err := Push(ctx, work, proto.PushParams{}); err != nil {
		t.Fatal(err)
	}

	git(t, work, "commit", "-q", "--amend", "-m", "two, amended")
	p = planOf(t, work)
	if got := commitIDs(p.Replaced); len(got) != 1 || got[0] != two || p.Lease != two || len(p.Commits) != 1 {
		t.Fatalf("after an amend: %+v", p)
	}
	if _, err := Push(ctx, work, proto.PushParams{}); err == nil {
		t.Fatal("a plain push replaced the remote branch")
	}
	if _, err := Push(ctx, work, proto.PushParams{Lease: p.Lease}); err != nil {
		t.Fatal(err)
	}
	if got, want := git(t, remote, "rev-parse", "main"), git(t, work, "rev-parse", "HEAD"); got != want {
		t.Errorf("remote at %s, want %s", got, want)
	}
	if p = planOf(t, work); len(p.Commits) != 0 || len(p.Replaced) != 0 {
		t.Errorf("after the push: %+v", p)
	}
}

// A new branch sends only what no branch of the remote has, and its first
// push sets its upstream unless told not to.
func TestAPushPlanForANewBranch(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "switch", "-q", "-c", "side")
	write(t, work, "s.txt", "s\n")
	side := commitAll(t, work, "side")
	p := planOf(t, work)
	if !p.NewBranch || p.Target != "side" || len(p.Replaced) != 0 {
		t.Fatalf("plan %+v", p)
	}
	if got := commitIDs(p.Commits); len(got) != 1 || got[0] != side {
		t.Fatalf("commits %v", got)
	}
	if _, err := Push(ctx, work, proto.PushParams{NoUpstream: true}); err != nil {
		t.Fatal(err)
	}
	if p = planOf(t, work); !p.NewBranch || len(p.Commits) != 0 {
		t.Errorf("after a push with no upstream: %+v", p)
	}
	git(t, work, "switch", "-q", "--detach")
	_, err := PlanPush(ctx, work)
	code(t, err, proto.CodeConflict)
}

// The status counts what a push would send whether or not the branch has an
// upstream. A branch with none counts its commits the remote lacks and is
// called new, as the push plan calls it, and the push publishes it under its
// own name and sets the upstream.
func TestTheStatusCountsANewBranchsCommitsAndAPushPublishesIt(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "b.txt", "b\n")
	commitAll(t, work, "one")
	if c := status(t, work).Checkout; c.Ahead != 1 || c.NewBranch {
		t.Fatalf("a branch with an upstream: %+v", c)
	}
	if _, err := Push(ctx, work, proto.PushParams{}); err != nil {
		t.Fatal(err)
	}
	if c := status(t, work).Checkout; c.Ahead != 0 || c.NewBranch {
		t.Fatalf("after its push: %+v", c)
	}

	git(t, work, "switch", "-q", "-c", "topic")
	if c := status(t, work).Checkout; c.Ahead != 0 || !c.NewBranch {
		t.Fatalf("a new branch with nothing of its own: %+v", c)
	}
	write(t, work, "c.txt", "c\n")
	commitAll(t, work, "two")
	write(t, work, "d.txt", "d\n")
	commitAll(t, work, "three")
	if c := status(t, work).Checkout; c.Ahead != 2 || !c.NewBranch {
		t.Fatalf("a new branch with two commits: %+v", c)
	}
	if p := planOf(t, work); !p.NewBranch || len(p.Commits) != 2 {
		t.Fatalf("its push plan: %+v", p)
	}
	if _, err := Push(ctx, work, proto.PushParams{}); err != nil {
		t.Fatal(err)
	}
	if up := gitx.UpstreamOf(work); up != "origin/topic" {
		t.Fatalf("the push set the upstream to %q", up)
	}
	if c := status(t, work).Checkout; c.Ahead != 0 || c.NewBranch {
		t.Fatalf("after it was published: %+v", c)
	}
}
