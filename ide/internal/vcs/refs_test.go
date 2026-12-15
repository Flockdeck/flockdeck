package vcs

import (
	"context"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Anything that can make a ref, an agent included, can make one named like a
// short commit id or like another ref, and git would read that name as the
// ref. A name the window sends that git could read two ways is refused by
// every method that takes one, and the full id still works.
func TestANameThatCouldLeadElsewhereIsRefused(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "r.txt", "first\n")
	one := commitAll(t, work, "one")
	write(t, work, "r.txt", "second\n")
	two := commitAll(t, work, "two")
	short := one[:7]
	git(t, work, "branch", short, two)
	git(t, work, "tag", "agent-made", two)
	git(t, work, "branch", "agent-made", one)

	calls := map[string]func(rev string) error{
		"show":       func(rev string) error { _, err := Show(ctx, work, rev); return err },
		"file at":    func(rev string) error { _, _, err := FileAt(ctx, work, "r.txt", rev); return err },
		"compare at": func(rev string) error { _, err := WorktreeDiff(ctx, work, rev); return err },
		"log":        func(rev string) error { _, err := Log(ctx, work, proto.LogParams{Ref: rev}); return err },
		"branch from": func(rev string) error {
			return CreateBranch(ctx, work, "from-"+strings.ReplaceAll(rev, "/", "-"), rev, false)
		},
		"tag at": func(rev string) error {
			return CreateTag(ctx, work, proto.TagCreateParams{Name: "at-" + rev[:min(len(rev), 12)], Commit: rev})
		},
		"bisect start": func(rev string) error { return bisectAndEnd(work, two, rev) },
	}
	for name, call := range calls {
		if e := code(t, call(short), proto.CodeConflict); e == nil || !strings.Contains(e.Message, "names") {
			t.Errorf("%s %s: %v", name, short, e)
		}
		// Show takes only ids, and refuses a name in any case.
		if err := call("agent-made"); err == nil {
			t.Errorf("%s took agent-made, which is a tag and a branch", name)
		}
	}
	// Named in full, the commit is the one meant.
	if d, err := Show(ctx, work, one); err != nil || d.ID != one {
		t.Errorf("show in full: %v %v", d.ID, err)
	}
	if err := CreateBranch(ctx, work, "from-full", one, false); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "rev-parse", "refs/heads/from-full"); got != one {
		t.Errorf("the branch is at %s, not %s", got, one)
	}
}

// bisectAndEnd starts a bisect between bad and good, and ends any it started.
func bisectAndEnd(work, bad, good string) error {
	_, err := BisectStart(context.Background(), work, bad, good)
	if err == nil {
		_ = Abort(context.Background(), work)
	}
	return err
}
