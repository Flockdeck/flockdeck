package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAddNewBranchRefusesARepositoryWithNoCommit covers a folder just made a
// repository. git 2.42 and later make an empty orphan branch from no commit,
// so a session in the new worktree started with none of the files.
func TestAddNewBranchRefusesARepositoryWithNoCommit(t *testing.T) {
	t.Parallel()
	if !gitAvailable() {
		t.Skip("git is not installed")
	}
	repo := t.TempDir()
	if _, err := run(repo, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "wt")
	err := AddNewBranch(repo, path, "session-1")
	if err == nil || !strings.Contains(err.Error(), "nothing is committed yet") {
		t.Fatalf("err = %v, want nothing is committed yet", err)
	}
	if branchExists(repo, "session-1") {
		t.Error("the branch was left behind")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the worktree folder is there: %v", err)
	}
}
