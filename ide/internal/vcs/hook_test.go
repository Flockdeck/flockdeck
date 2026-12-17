package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// hook writes a hook that prints said and fails, at path.
func hook(t *testing.T, path, said string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho '"+said+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A commit a repository's hook stopped says so, with what the hook printed
// below: git adds nothing of its own, and the hook's words alone did not say
// where they came from. The hook may be in the hooks folder or where
// core.hooksPath points, a path taken from the top of the working tree.
func TestACommitAHookStoppedSaysSo(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, work string)
	}{
		{"pre-commit in the hooks folder", func(t *testing.T, work string) {
			hook(t, filepath.Join(work, ".git", "hooks", "pre-commit"), "lint: a.txt has tabs")
		}},
		{"commit-msg under core.hooksPath", func(t *testing.T, work string) {
			hook(t, filepath.Join(work, "githooks", "commit-msg"), "lint: a.txt has tabs")
			git(t, work, "config", "core.hooksPath", "githooks")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			work, _ := repos(t)
			head := git(t, work, "rev-parse", "HEAD")
			if gitx.CommitHooks(ctx, work) {
				t.Fatal("a repository with only git's sample hooks has a commit hook")
			}
			c.setup(t, work)
			write(t, work, "a.txt", "changed\n")
			_, err := Commit(ctx, work, []string{"a.txt"}, "tabs", head)
			code(t, err, proto.CodeGit)
			pe := err.(*proto.Error)
			if pe.Message != hookStoppedMessage {
				t.Errorf("message %q, want %q", pe.Message, hookStoppedMessage)
			}
			if !strings.Contains(pe.Detail, "lint: a.txt has tabs") {
				t.Errorf("detail %q does not have what the hook printed", pe.Detail)
			}
		})
	}
}

// A commit git itself refused is told in git's words, though the repository
// has a hook: here the hook lets it through and git has no name for it.
func TestACommitGitRefusedIsNotPutOnAHook(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	path := filepath.Join(work, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, work, "config", "user.name", "")
	write(t, work, "a.txt", "changed\n")
	_, err := Commit(ctx, work, []string{"a.txt"}, "nameless", head)
	code(t, err, proto.CodeGit)
	if pe := err.(*proto.Error); pe.Message == hookStoppedMessage || !strings.Contains(pe.Message+pe.Detail, "ident") {
		t.Errorf("message %q, detail %q: want git's own words about the name", pe.Message, pe.Detail)
	}
}
