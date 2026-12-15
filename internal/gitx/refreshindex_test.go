package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/gitx/gitxtest"
)

// A refresh writes the stat data of files whose content is unchanged, so git
// no longer counts them as possibly changed; with the index lock held by
// another git it fails at once, and leaves the lock and the index alone.
func TestRefreshIndexWritesStaleStatOnceAndNeverWaitsForTheLock(t *testing.T) {
	repo := newRepo(t)
	writeIn(t, repo, "a.txt", "a\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "one")
	stale := func() string {
		t.Helper()
		out, err := ReadOnly(context.Background(), repo, "diff-files", "--name-only")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}

	unchanged := gitxtest.StaleStat(t, repo, "a.txt")
	if got := stale(); got != "a.txt" {
		t.Fatalf("before the refresh git counts %q as possibly changed, want a.txt", got)
	}
	lock := filepath.Join(repo, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := RefreshIndex(context.Background(), repo); err == nil {
		t.Fatal("a refresh with the index lock held did not fail")
	}
	if took := time.Since(start); took >= lockPoll*5 {
		t.Errorf("a refresh with the lock held took %v; it waited", took)
	}
	unchanged()
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("the other git's lock is gone: %v", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}

	if err := RefreshIndex(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	if got := stale(); got != "" {
		t.Fatalf("after the refresh git counts %q as possibly changed", got)
	}
}
