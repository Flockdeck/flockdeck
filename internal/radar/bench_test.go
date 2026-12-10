package radar

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func gitOut(tb testing.TB, dir string, args ...string) string {
	tb.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		tb.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// syntheticRepo makes a repository of n small files.
func syntheticRepo(tb testing.TB, n int) string {
	tb.Helper()
	repo := tb.TempDir()
	run := func(args ...string) { gitOut(tb, repo, args...) }
	run("init", "-q", "--initial-branch=main")
	for i := 0; i < n; i++ {
		dir := filepath.Join(repo, "d"+strconv.Itoa(i%40))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			tb.Fatal(err)
		}
		body := strings.Repeat("line of text\n", 30)
		if err := os.WriteFile(filepath.Join(dir, "f"+strconv.Itoa(i)+".txt"), []byte(body), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	run("add", "-A")
	run("commit", "-q", "-m", "synthetic")
	return repo
}
