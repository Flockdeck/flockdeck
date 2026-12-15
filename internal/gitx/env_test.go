package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A host started with git's repository variables set, from a hook or a shell
// inside a rebase, still runs each command on the checkout it names: with
// GIT_DIR and the rest passed on, every command acted on that other
// repository.
func TestTheRepositoryVariablesTheHostStartedUnderAreIgnored(t *testing.T) {
	checkout, other := newRepo(t), newRepo(t)
	writeIn(t, checkout, "only-here.txt", "x\n")
	otherGit := filepath.Join(other, ".git")
	for name, value := range map[string]string{
		"GIT_DIR": otherGit, "GIT_WORK_TREE": other, "GIT_COMMON_DIR": otherGit,
		"GIT_INDEX_FILE": filepath.Join(otherGit, "index"), "GIT_OBJECT_DIRECTORY": filepath.Join(otherGit, "objects"),
	} {
		t.Setenv(name, value)
	}
	common, err := CommonDir(checkout)
	if err != nil || !sameFile(common, filepath.Join(checkout, ".git")) {
		t.Errorf("common dir %q, %v", common, err)
	}
	status, err := ReadOnly(context.Background(), checkout, "status", "--porcelain")
	if err != nil || !strings.Contains(status, "only-here.txt") {
		t.Errorf("status %q, %v", status, err)
	}
}

func sameFile(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}
