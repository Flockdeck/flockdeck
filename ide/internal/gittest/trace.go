package gittest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Runs is the git commands f starts, from git's own trace: each command git
// runs as itself names its arguments there once. It sets GIT_TRACE for f, so
// its test cannot run in parallel.
func Runs(t *testing.T, f func()) []string {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	f()
	t.Setenv("GIT_TRACE", "")
	b, err := os.ReadFile(trace)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var runs []string
	for line := range strings.SplitSeq(string(b), "\n") {
		if _, cmd, ok := strings.Cut(line, "trace: built-in: "); ok {
			runs = append(runs, cmd)
		}
	}
	return runs
}
