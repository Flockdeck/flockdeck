package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Only Git LFS's own filter commands count as its standard filters.
func TestStandardLFSFilter(t *testing.T) {
	t.Parallel()
	cases := []struct {
		key, value string
		want       bool
	}{
		{"filter.lfs.clean", "git-lfs clean -- %f", true},
		{"filter.lfs.smudge", "git-lfs smudge -- %f", true},
		{"filter.lfs.process", "git-lfs filter-process", true},
		{"filter.lfs.clean", "git-lfs clean -- %f; evil", false},
		{"filter.lfs.process", "", false},
		{"filter.other.clean", "git-lfs clean -- %f", false},
		{"filter.lfs.required", "true", false},
	}
	for _, c := range cases {
		if got := StandardLFSFilter(c.key, c.value); got != c.want {
			t.Errorf("StandardLFSFilter(%q, %q) = %v, want %v", c.key, c.value, got, c.want)
		}
	}
}

// Hooks are blanked for the commands Flockdeck runs by itself, and kept for
// the ones a person asks for.
func TestConfigForBlanksHooksOnlyWhereNoneAreWanted(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	repo := newRepo(t)
	marker := filepath.Join(repo, "hook-ran.txt")
	body := "#!/bin/sh\necho ran >> \"" + filepath.ToSlash(marker) + "\"\n"
	hooks := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-index-change", "reference-transaction", "post-commit"} {
		if err := os.WriteFile(filepath.Join(hooks, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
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
