// Package gitxtest helps tests of code that runs git on a working tree.
package gitxtest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// StaleStat sets the modification time of files in dir an hour back, so the
// index's record of them is stale though their content is not, and returns a
// check that fails the test if dir's index has been written since. Porcelain
// git diff, and git status without --no-optional-locks, rewrite the index on
// seeing stale stat data, taking index.lock under whoever else works there.
func StaleStat(t testing.TB, dir string, files ...string) (unchanged func()) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	for _, f := range files {
		if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(f)), old, old); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-path", "index")
	cmd.Dir = dir
	sysproc.NoWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse: %v", err)
	}
	index := strings.TrimSpace(string(out))
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if after, err := os.ReadFile(index); err != nil || !bytes.Equal(after, before) {
			t.Fatalf("the index of %s was written (%v)", dir, err)
		}
	}
}
