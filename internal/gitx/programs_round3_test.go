package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fileURL spells a folder as a file:// URL, with every "-" written %2D as git
// reads it back.
func fileURL(dir string, host string) string {
	p := filepath.ToSlash(dir)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "file://" + host + strings.ReplaceAll(p, "-", "%2D")
}

func TestConfigForBlanksHooksOnlyWhereNoneAreWanted(t *testing.T) {
	has := func(args ...string) bool {
		for _, a := range configFor(args) {
			if strings.HasPrefix(a, "core.hooksPath=") {
				return true
			}
		}
		return false
	}
	for _, c := range []string{"status", "diff", "update-index", "add", "update-ref", "rev-parse", "config"} {
		if !has(c) {
			t.Errorf("git %s keeps the repository's hooks", c)
		}
	}
	for _, c := range []string{"commit", "push", "pull", "fetch", "worktree"} {
		if has(c) {
			t.Errorf("git %s has its hooks blanked", c)
		}
	}
}

// git run in the background runs none of the hooks the repository holds.
func TestBackgroundGitRunsNoHooks(t *testing.T) {
	repo := newRepo(t)
	marker := filepath.Join(repo, "hook-ran.txt")
	body := "#!/bin/sh\necho ran >> \"" + filepath.ToSlash(marker) + "\"\n"
	hooks := filepath.Join(repo, ".git", "hooks")
	for _, name := range []string{"post-index-change", "reference-transaction", "post-commit"} {
		writeHook(t, hooks, name, body)
	}
	ran := func() bool { _, err := os.Stat(marker); return err == nil }

	// Without Flockdeck's setting, this git runs them, or there is nothing to prove.
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	plain := exec.Command("git", "add", "--all")
	plain.Dir = repo
	if out, err := plain.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}
	if !ran() {
		t.Skip("this git ran no post-index-change hook, so there is nothing to stop")
	}
	os.Remove(marker)
	gitRun(t, repo, "reset", "-q")
	os.Remove(marker)

	if _, err := run(repo, "add", "--all"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(repo, "update-ref", "refs/heads/probe", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(repo, "update-ref", "-d", "refs/heads/probe"); err != nil {
		t.Fatal(err)
	}
	if ran() {
		t.Error("a background git command ran a hook the repository holds")
	}
}

func writeHook(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}
