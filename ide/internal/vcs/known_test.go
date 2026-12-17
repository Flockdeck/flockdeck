package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
)

// Nearly every call checks its folder is in a working tree first, a run of
// git that costs 50 to 100 ms on Windows. A folder git said yes for is not
// asked again while it and its repository stay the same.
func TestAFolderInARepositoryIsAskedOfGitOnce(t *testing.T) {
	work, _ := repos(t)
	sub := filepath.Join(work, "sub")
	write(t, sub, "x.txt", "x\n")
	if prefix, err := repo(ctx, sub); err != nil || prefix != "sub/" {
		t.Fatalf("first: %q %v", prefix, err)
	}
	runs := gittest.Runs(t, func() {
		if prefix, err := repo(ctx, sub); err != nil || prefix != "sub/" {
			t.Fatalf("again: %q %v", prefix, err)
		}
	})
	if len(runs) != 0 {
		t.Fatalf("asked git again:\n%s", strings.Join(runs, "\n"))
	}
}

// Where a folder is not in a working tree, or no longer is, repo says what
// git says, as it did before it remembered anything: a folder in .git, a
// bare repository and a folder in none are never remembered, and a folder
// removed, or whose repository was removed or made inside it, is asked of
// git again. A repository made again in the same place gives the same
// answer, whether or not it is asked again: Linux may give the new .git the
// old one's inode.
func TestARememberedFolderIsAskedAgainOnceItChanges(t *testing.T) {
	// The answer of git itself, with nothing remembered.
	asked := func(dir string) (string, string) {
		prefix, _, err := repoAsking(ctx, dir)
		if err != nil {
			return "", err.Error()
		}
		return prefix, ""
	}
	check := func(t *testing.T, dir string) {
		t.Helper()
		wantPrefix, wantErr := asked(dir)
		for range 2 {
			prefix, err := repo(ctx, dir)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if prefix != wantPrefix || got != wantErr {
				t.Fatalf("%s: %q %q, git says %q %q", dir, prefix, got, wantPrefix, wantErr)
			}
		}
	}
	remember := func(t *testing.T, dir string) {
		t.Helper()
		if _, err := repo(ctx, dir); err != nil {
			t.Fatal(err)
		}
		if _, ok := known.get(dir); !ok {
			t.Fatalf("%s was not remembered", dir)
		}
	}
	t.Run("a folder in .git", func(t *testing.T) {
		work, _ := repos(t)
		check(t, filepath.Join(work, ".git"))
		check(t, filepath.Join(work, ".git", "refs"))
	})
	t.Run("a bare repository", func(t *testing.T) {
		_, remote := repos(t)
		check(t, remote)
	})
	t.Run("a folder in no repository", func(t *testing.T) {
		check(t, t.TempDir())
	})
	t.Run("a folder removed", func(t *testing.T) {
		work, _ := repos(t)
		sub := filepath.Join(work, "sub")
		write(t, sub, "x.txt", "x\n")
		remember(t, sub)
		if err := os.RemoveAll(sub); err != nil {
			t.Fatal(err)
		}
		check(t, sub)
	})
	t.Run("its repository removed", func(t *testing.T) {
		work, _ := repos(t)
		remember(t, work)
		if err := os.RemoveAll(filepath.Join(work, ".git")); err != nil {
			t.Fatal(err)
		}
		check(t, work)
	})
	t.Run("its repository made again", func(t *testing.T) {
		work, _ := repos(t)
		remember(t, work)
		if err := os.RemoveAll(filepath.Join(work, ".git")); err != nil {
			t.Fatal(err)
		}
		git(t, work, "init", "-q")
		check(t, work)
	})
	t.Run("a repository made inside it", func(t *testing.T) {
		work, _ := repos(t)
		sub := filepath.Join(work, "sub")
		write(t, sub, "x.txt", "x\n")
		remember(t, sub)
		git(t, sub, "init", "-q")
		check(t, sub)
		if prefix, _ := repo(ctx, sub); prefix != "" {
			t.Fatalf("prefix %q in the repository made inside", prefix)
		}
	})
}
