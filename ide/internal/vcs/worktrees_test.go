package vcs

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestWorktreesAreRemovedOnlyCleanAndMerged(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	find := func(used InUse) proto.Worktree {
		t.Helper()
		trees, err := Worktrees(ctx, work, used)
		if err != nil || len(trees) != 2 {
			t.Fatalf("%v %+v", err, trees)
		}
		return trees[1]
	}
	tree := find(nil)
	if tree.Branch != "topic" || tree.Kept != "" || !tree.Merged {
		t.Fatalf("a new tree: %+v", tree)
	}
	if got := find(func(string) bool { return true }); got.Kept == "" {
		t.Fatalf("a tree in use may be removed: %+v", got)
	}

	write(t, path, "new.txt", "x\n")
	if err := RemoveWorktree(ctx, work, tree.Path, nil); err == nil {
		t.Fatal("a dirty tree was removed")
	}
	git(t, path, "add", "new.txt")
	git(t, path, "commit", "-m", "work")
	if err := RemoveWorktree(ctx, work, tree.Path, nil); err == nil {
		t.Fatal("an unmerged tree was removed")
	}
	code(t, RemoveWorktree(ctx, work, work, nil), proto.CodeConflict)
	code(t, RemoveWorktree(ctx, work, t.TempDir(), nil), proto.CodeNotFound)

	git(t, work, "merge", "topic")
	if err := RemoveWorktree(ctx, work, tree.Path, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the folder stayed: %v", err)
	}
}

func TestOverlapOfSharedFilesAndConflictingLines(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	write(t, work, "shared.txt", "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\n")
	write(t, work, "clash.txt", "same\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-m", "base")
	var paths []string
	for i, branch := range []string{"a", "b"} {
		path, err := NewWorktree(ctx, work, branch)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
		// Different ends of one file merge; the same line does not.
		text := []string{
			"A\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\n",
			"one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nB\n",
		}[i]
		write(t, path, "shared.txt", text)
		write(t, path, "clash.txt", branch+"\n")
	}
	// One committed and one not: both count.
	git(t, paths[0], "commit", "-am", "a")

	trees, err := Worktrees(ctx, work, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := Overlaps(ctx, work, trees)
	if len(got) != 1 {
		t.Fatalf("overlaps: %+v", got)
	}
	slices.Sort(got[0].Files)
	if !slices.Equal(got[0].Files, []string{"clash.txt", "shared.txt"}) || !slices.Equal(got[0].Conflicts, []string{"clash.txt"}) {
		t.Fatalf("overlap: %+v", got[0])
	}
}
