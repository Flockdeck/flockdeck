package gitx

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The conflicted files of a merge preview are read with two git processes
// whatever their number: one for the sizes, and one for the contents of
// those under the limit. A file over it is not read, nor is a path the tree
// lacks.
func TestScratchBlobsReadsUnderTheLimitInTwoProcesses(t *testing.T) {
	repo := newRepo(t)
	writeIn(t, repo, "small.txt", "small\n")
	writeIn(t, repo, "big.txt", strings.Repeat("x", 4096))
	commitIn(t, repo, "other.txt", "other\n", "files")
	tree := strings.TrimSpace(gitRun(t, repo, "rev-parse", "HEAD^{tree}"))
	common, err := CommonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewScratch(common)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	var mu sync.Mutex
	var runs int
	withHook(t, func(_ context.Context, args []string) error {
		if slices.Contains(args, "cat-file") {
			mu.Lock()
			runs++
			mu.Unlock()
		}
		return nil
	})
	got, err := ScratchBlobs(context.Background(), repo, s, tree, []string{"small.txt", "big.txt", "gone.txt", "other.txt"}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["small.txt"] != "small\n" || got["other.txt"] != "other\n" {
		t.Fatalf("%q", got)
	}
	if runs != 2 {
		t.Fatalf("%d cat-file processes", runs)
	}
}
