package gitx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A .git file that names a network share is refused before git runs, from
// the folder that holds it and from any folder below: git on Windows would
// connect to the share, signed in as the user. The name is one no network
// answers for.
func TestAGitFileNamingANetworkShareIsRefused(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("only Windows reads a path as naming another machine")
	}
	for _, gitdir := range []string{`\\flockdeck-test.invalid\share\repo.git`, `//flockdeck-test.invalid/share/repo.git`, `\\?\UNC\flockdeck-test.invalid\share\repo.git`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+gitdir+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		sub := filepath.Join(dir, "sub")
		if err := os.Mkdir(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, at := range []string{dir, sub} {
			if _, err := ReadOnly(context.Background(), at, "status"); !errors.Is(err, ErrFarGitDir) {
				t.Errorf("%s from %s: %v", gitdir, at, err)
			}
		}
	}
}

// What counts as another machine on Windows, and a repository kept on the
// same share as its working tree, which is not refused.
func TestWhatIsFar(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("only Windows reads a path as naming another machine")
	}
	for _, c := range []struct {
		tree, path string
		want       bool
	}{
		{`C:\work`, `\\server\share\repo.git`, true},
		{`C:\work`, `//server/share/repo.git`, true},
		{`C:\work`, `\\?\UNC\server\share\repo.git`, true},
		{`C:\work`, `C:\repos\repo.git\worktrees\work`, false},
		{`C:\work`, `\\?\C:\repos\repo.git`, false},
		{`\\server\share\work`, `\\server\share\repo.git`, false},
		{`\\server\share\work`, `\\other\share\repo.git`, true},
	} {
		if got := far(c.tree, c.path); got != c.want {
			t.Errorf("far(%s, %s) = %v", c.tree, c.path, got)
		}
	}
}

// BenchmarkFarGitDir is the check every git run starts with, from a
// repository's top, from three folders down, and from a linked worktree,
// whose .git file it reads.
func BenchmarkFarGitDir(b *testing.B) {
	repo := b.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		b.Fatal(err)
	}
	deep := filepath.Join(repo, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		b.Fatal(err)
	}
	tree := b.TempDir()
	if err := os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: "+filepath.Join(repo, ".git", "worktrees", "t")+"\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	for name, dir := range map[string]string{"top": repo, "deep": deep, "worktree": tree} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if err := farGitDir(dir); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
