package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStandardLFSFilter(t *testing.T) {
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

func TestDiffsAreToldNotToRunATextconv(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git is not installed")
	}
	found := false
	for _, f := range diffFlags {
		if f == "--no-textconv" {
			found = true
		}
	}
	if !found {
		t.Fatal("the diff flags do not turn textconv off")
	}
	repo := newRepo(t)
	marker := filepath.Join(repo, "textconv-ran.txt")
	script := filepath.Join(t.TempDir(), "conv.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho ran > \""+filepath.ToSlash(marker)+"\"\ncat \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.md diff=evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "config", "diff.evil.textconv", filepath.ToSlash(script))
	// Without the flag git runs it, or there is nothing to prove.
	plain := exec.Command("git", "diff", "--no-ext-diff")
	plain.Dir = repo
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _ = plain.Output()
	if _, err := os.Stat(marker); err != nil {
		t.Skip("this git ran no textconv, so there is nothing to stop")
	}
	os.Remove(marker)
	if _, err := Diff(repo, "README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the panel's diff ran the repository's textconv program")
	}
}
