package vcs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// diverge has another clone push a change to file, and work commit its own
// change to mine, and fetches.
func diverge(t *testing.T, work, remote, file, mine string) {
	t.Helper()
	other := t.TempDir()
	git(t, other, "clone", "-q", remote, ".")
	setup(t, other)
	write(t, other, file, "theirs "+file+"\n")
	commitAll(t, other, "theirs")
	git(t, other, "push", "-q")
	write(t, work, mine, "mine\n")
	commitAll(t, work, "mine")
}

// A branch that has moved on is pulled only once a merge or rebase is asked
// for; each catches up with what was pushed.
func TestAPullMergesOrRebasesWhenAsked(t *testing.T) {
	t.Parallel()
	work, remote := repos(t)
	diverge(t, work, remote, "theirs.txt", "mine.txt")
	_, err := Pull(ctx, work, "")
	if e := code(t, err, proto.CodeConflict); e == nil || e.Detail != "diverged" {
		t.Fatalf("a fast-forward pull: %v", err)
	}
	if res, err := Pull(ctx, work, proto.PullMerge); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if parents := strings.Fields(git(t, work, "rev-list", "--parents", "-n", "1", "HEAD")); len(parents) != 3 {
		t.Errorf("HEAD is not a merge: %v", parents)
	}

	diverge(t, work, remote, "later.txt", "mine2.txt")
	if res, err := Pull(ctx, work, proto.PullRebase); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	git(t, work, "merge-base", "--is-ancestor", "origin/main", "HEAD")
	if merges := git(t, work, "rev-list", "--merges", "origin/main..HEAD"); merges != "" {
		t.Errorf("not replayed on top: merges %s", merges)
	}
}

// A pull that conflicts stops with the files to resolve and the operation
// under way, its blocks holding what both started from.
func TestAPullThatConflictsStops(t *testing.T) {
	t.Parallel()
	work, remote := repos(t)
	diverge(t, work, remote, "a.txt", "a.txt")
	res, err := Pull(ctx, work, proto.PullRebase)
	if err != nil || len(res.Conflicts) != 1 || res.Conflicts[0].Path != "a.txt" {
		t.Fatal(res, err)
	}
	if op := operationOf(t, work); op != proto.OperationRebase {
		t.Fatalf("operation %q", op)
	}
	if err := Abort(ctx, work); err != nil {
		t.Fatal(err)
	}
	res, err = Pull(ctx, work, proto.PullMerge)
	if err != nil || len(res.Conflicts) != 1 {
		t.Fatal(res, err)
	}
	if op := operationOf(t, work); op != proto.OperationMerge {
		t.Fatalf("operation %q", op)
	}
	if b, _ := os.ReadFile(filepath.Join(work, "a.txt")); !strings.Contains(string(b), "|||||||") {
		t.Errorf("no base in the conflict: %q", b)
	}
	// Nothing else starts while it is under way.
	_, err = Pull(ctx, work, proto.PullRebase)
	code(t, err, proto.CodeConflict)
}

// Every pull, a fast-forward too, is refused where the repository's own
// settings name a filter git would run as it writes the files.
func TestEveryPullPassesTheWriteGate(t *testing.T) {
	t.Parallel()
	for _, mode := range []proto.PullMode{"", proto.PullMerge, proto.PullRebase} {
		t.Run(string(mode)+"pull", func(t *testing.T) {
			work, remote := repos(t)
			diverge(t, work, remote, "theirs.txt", "mine.txt")
			if mode == "" {
				// Behind only, so a fast-forward would move HEAD.
				git(t, work, "reset", "-q", "--hard", "HEAD~1")
			}
			before := git(t, work, "rev-parse", "HEAD")
			git(t, work, "config", "filter.x.smudge", "cat")
			_, err := Pull(ctx, work, mode)
			code(t, err, proto.CodeGit)
			if after := git(t, work, "rev-parse", "HEAD"); after != before {
				t.Errorf("HEAD moved from %s to %s", before, after)
			}
		})
	}
}

type keptMode proto.PullMode

func (k keptMode) PullMode(string) proto.PullMode { return proto.PullMode(k) }

// A pull that names no mode uses the one the project keeps on the host, so
// every device pulls the same way.
func TestAPullUsesTheProjectsKeptMode(t *testing.T) {
	t.Parallel()
	work, remote := repos(t)
	diverge(t, work, remote, "theirs.txt", "mine.txt")
	srv := api.New(api.Options{})
	Register(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, nil, keptMode(proto.PullMerge), nil)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	if e := c.Call("vcs.pull", proto.PullParams{}, nil); e != nil {
		t.Fatal(e)
	}
	if parents := strings.Fields(git(t, work, "rev-list", "--parents", "-n", "1", "HEAD")); len(parents) != 3 {
		t.Errorf("HEAD is not a merge: %v", parents)
	}
}
