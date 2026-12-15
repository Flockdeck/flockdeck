package radar

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/internal/gitx"
)

// A forecast snapshots each tree and merges the pairs again within seconds of
// a file changing. The same work snapshotted again is the same commit, and
// the merge of a pair already merged is answered without git: here the second
// scratch store is closed, and git could not run in it.
func TestPredictKeepsTheAnswerForTheSameWork(t *testing.T) {
	root := filepath.Join(t.TempDir(), "orchard")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q", "-b", "main")
	write := func(dir, text string) {
		if err := os.WriteFile(filepath.Join(dir, "pears.txt"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(root, "one\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-q", "-m", "one")
	other := filepath.Join(filepath.Dir(root), "other")
	git(t, root, "worktree", "add", "-q", "-b", "other", other)
	write(root, "two\n")
	write(other, "three\n")

	ctx := context.Background()
	common, err := gitx.CommonDir(root)
	if err != nil {
		t.Fatal(err)
	}
	snap := func(s *gitx.Scratch) (a, b string) {
		t.Helper()
		sa, err := gitx.Snapshot(ctx, root, s, "", true)
		if err != nil {
			t.Fatal(err)
		}
		sb, err := gitx.Snapshot(ctx, other, s, "", true)
		if err != nil {
			t.Fatal(err)
		}
		return sa.Commit, sb.Commit
	}
	first, err := gitx.NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	a, b := snap(first)
	paths, clean, err := Predict(ctx, root, first, a, b)
	if err != nil || clean || !slices.Equal(paths, []string{"pears.txt"}) {
		t.Fatalf("the first merge: %v, clean %v, %v", paths, clean, err)
	}
	first.Close()

	second, err := gitx.NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	if a2, b2 := snap(second); a2 != a || b2 != b {
		t.Fatalf("the same work snapshotted again is %s and %s, was %s and %s", a2, b2, a, b)
	}
	second.Close()
	paths, clean, err = Predict(ctx, root, second, a, b)
	if err != nil || clean || !slices.Equal(paths, []string{"pears.txt"}) {
		t.Fatalf("the same pair again: %v, clean %v, %v", paths, clean, err)
	}
}
