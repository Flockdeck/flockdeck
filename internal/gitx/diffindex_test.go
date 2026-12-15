package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/gitx/gitxtest"
)

// Showing a file's change leaves the index alone: git diff against HEAD
// rewrites it on finding stale stat data, taking index.lock under an agent's
// own git commands in the same working tree.
func TestDiffLeavesTheIndexAlone(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "one")
	// The same size as before, and with stat data as stale as b.txt's.
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("A.txt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	unchanged := gitxtest.StaleStat(t, repo, "a.txt", "b.txt")
	out, err := Diff(repo, "a.txt")
	unchanged()
	if err != nil || !strings.Contains(out, "+A.txt") {
		t.Fatalf("diff %q, %v", out, err)
	}
	if out, err := Diff(repo, "b.txt"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("an unchanged file with stale stat data: %q, %v", out, err)
	}
	unchanged()
}
