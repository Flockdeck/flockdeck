package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The work kept is the working tree as it is, on HEAD, without what is
// ignored, and the checkout's index and status are as they were. A
// checkout with nothing to keep gives no commit.
func TestKeepWorkLeavesTheCheckoutAsItWas(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	writeIn(t, repo, ".gitignore", "build/\n")
	head := commitIn(t, repo, "a.txt", "one\n", "first")
	if kept, err := KeepWork(ctx, repo, "kept"); err != nil || kept != "" {
		t.Fatalf("a clean checkout kept %q, %v", kept, err)
	}
	writeIn(t, repo, "a.txt", "two\n")
	writeIn(t, repo, "new.txt", "new\n")
	writeIn(t, repo, "staged.txt", "staged\n")
	gitRun(t, repo, "add", "staged.txt")
	if err := os.MkdirAll(filepath.Join(repo, "build"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeIn(t, repo, "build/out.bin", "ignored\n")
	before := gitRun(t, repo, "status", "--porcelain")
	kept, err := KeepWork(ctx, repo, "kept")
	if err != nil {
		t.Fatal(err)
	}
	if after := gitRun(t, repo, "status", "--porcelain"); after != before {
		t.Errorf("status went from %q to %q", before, after)
	}
	if parent := strings.TrimSpace(gitRun(t, repo, "rev-parse", kept+"^")); parent != head {
		t.Errorf("kept on %s, not HEAD %s", parent, head)
	}
	for file, want := range map[string]string{"a.txt": "two\n", "new.txt": "new\n", "staged.txt": "staged\n"} {
		if got := gitRun(t, repo, "show", kept+":"+file); got != want {
			t.Errorf("%s kept as %q", file, got)
		}
	}
	if files := gitRun(t, repo, "ls-tree", "-r", "--name-only", kept); strings.Contains(files, "build/") {
		t.Errorf("kept what is ignored: %s", files)
	}
	if got := gitRun(t, repo, "rev-parse", "HEAD"); strings.TrimSpace(got) != head {
		t.Errorf("HEAD moved to %s", got)
	}
}
