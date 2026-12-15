package gitx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// configRuns counts the git config commands started while the test runs.
func configRuns(t *testing.T) func() int {
	t.Helper()
	var mu sync.Mutex
	n := 0
	withHook(t, func(_ context.Context, args []string) error {
		if len(args) > 0 && args[0] == "config" {
			mu.Lock()
			n++
			mu.Unlock()
		}
		return nil
	})
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		return n
	}
}

// refused says which key UnsafeReadConfig refused for dir, "" for none.
func refused(t *testing.T, dir string) string {
	t.Helper()
	err := UnsafeReadConfig(context.Background(), dir)
	var unsafe *UnsafeConfigError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &unsafe):
		return unsafe.Key
	}
	t.Fatal(err)
	return ""
}

// The configuration is asked about once its files are known, and not again
// while they stay the same.
func TestTheConfigurationIsAskedAgainOnlyWhenItChanges(t *testing.T) {
	repo := newRepo(t)
	runs := configRuns(t)
	for range 5 {
		if key := refused(t, repo); key != "" {
			t.Fatalf("refused %s", key)
		}
	}
	if n := runs(); n != 1 {
		t.Errorf("five checks ran git config %d times, want 1", n)
	}
	if err := UnsafeWriteConfig(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	if n := runs(); n != 1 {
		t.Errorf("a write check after them ran git config %d times in all, want 1", n)
	}
}

// An edit is seen by the next check, even one that keeps the file's size and
// modification time.
func TestAnEditOfTheSameSizeAndTimeIsSeenAtOnce(t *testing.T) {
	repo := newRepo(t)
	config := filepath.Join(repo, ".git", "config")
	base, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	safe := "[lfs]\n\turl = https://example.com/aaaa\n"
	unsafe := "[filter \"x\"]\n\tclean = cat\n"
	unsafe += "#" + strings.Repeat("x", len(safe)-len(unsafe)-2) + "\n"
	if len(safe) != len(unsafe) {
		t.Fatalf("sizes %d and %d", len(safe), len(unsafe))
	}
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	put := func(text string) {
		t.Helper()
		if err := os.WriteFile(config, append(append([]byte{}, base...), text...), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(config, at, at); err != nil {
			t.Fatal(err)
		}
	}
	put(safe)
	for range 3 {
		if key := refused(t, repo); key != "" {
			t.Fatalf("refused %s", key)
		}
	}
	put(unsafe)
	if key := refused(t, repo); key != "filter.x.clean" {
		t.Errorf("after the edit refused %q, want filter.x.clean", key)
	}
	put(safe)
	if key := refused(t, repo); key != "" {
		t.Errorf("after the edit was undone refused %q", key)
	}
}

// A linked worktree reads the main checkout's configuration, and an edit of
// it is seen from the worktree.
func TestALinkedWorktreeSeesAnEditOfTheSharedConfiguration(t *testing.T) {
	repo := newRepo(t)
	tree := filepath.Join(t.TempDir(), "tree")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "side", tree)
	runs := configRuns(t)
	for range 3 {
		if key := refused(t, tree); key != "" {
			t.Fatalf("refused %s", key)
		}
	}
	if n := runs(); n != 1 {
		t.Errorf("three checks ran git config %d times, want 1", n)
	}
	gitRun(t, repo, "config", "filter.x.process", "cat")
	if key := refused(t, tree); key != "filter.x.process" {
		t.Errorf("after the edit refused %q, want filter.x.process", key)
	}
}

// A folder that becomes a repository of its own is asked about as that one.
func TestAFolderThatBecomesARepositoryIsAskedAgain(t *testing.T) {
	repo := newRepo(t)
	gitRun(t, repo, "config", "merge.x.driver", "cat")
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := UnsafeWriteConfig(context.Background(), sub); err == nil {
			t.Fatal("the outer repository's merge driver was not refused")
		}
	}
	gitRun(t, sub, "init", "-q")
	if err := UnsafeWriteConfig(context.Background(), sub); err != nil {
		t.Errorf("the new repository was refused: %v", err)
	}
}

// A configuration file over maxKeptConfig is not kept, so it is not read
// whole on every check; one at the limit is.
func TestALargeConfigFileIsNotKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(strings.Repeat("#", maxKeptConfig)), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := readConfigFile(path); err != nil || len(f.data) != maxKeptConfig {
		t.Fatalf("a file at the limit: %d bytes, %v", len(f.data), err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("#", maxKeptConfig+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfigFile(path); !errors.Is(err, errConfigTooLarge) {
		t.Errorf("a file over the limit: %v", err)
	}
	if readAll([]string{path}) != nil {
		t.Error("a list holding a file over the limit is kept")
	}
}
