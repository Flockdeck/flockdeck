package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// TestALockAKilledGitLeftIsToldAndRemovedOnlyWhenStale covers a git killed
// part way, which leaves .git/index.lock: every git command that writes the
// index then failed until the file was deleted by hand.
func TestALockAKilledGitLeftIsToldAndRemovedOnlyWhenStale(t *testing.T) {
	work, _ := repos(t)
	lock := filepath.Join(work, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	was := stale
	t.Cleanup(func() { stale = was })
	isStale := false
	var asked []string
	stale = func(p string) bool {
		asked = append(asked, p)
		_, err := os.Lstat(p)
		return err == nil && isStale
	}

	if status(t, work).StaleLock {
		t.Fatal("a lock that may be a running git's is not told as stale")
	}
	code(t, Unlock(ctx, work), proto.CodeConflict)
	if _, err := os.Lstat(lock); err != nil {
		t.Fatal("a lock that may be in use was removed")
	}

	isStale = true
	if !status(t, work).StaleLock {
		t.Fatal("a stale lock is told")
	}
	if err := Unlock(ctx, work); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(lock); !os.IsNotExist(err) {
		t.Fatalf("the lock is still there: %v", err)
	}
	for _, p := range asked {
		if !strings.EqualFold(filepath.Clean(p), filepath.Clean(lock)) {
			t.Errorf("asked about %s, want %s", p, lock)
		}
	}
	// Gone, unlocking again does nothing.
	if err := Unlock(ctx, work); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "a.txt")
}

// A lock replaced while it was judged stale, by a git that ended and another
// that started, is the new git's: it is left, and Unlock says so.
func TestALockReplacedWhileJudgedIsLeft(t *testing.T) {
	work, _ := repos(t)
	lock := filepath.Join(work, ".git", "index.lock")
	if err := os.WriteFile(lock, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	was := stale
	t.Cleanup(func() { stale = was })
	stale = func(p string) bool {
		// The old git ends and a new one takes the lock as the check runs.
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
		return true
	}
	code(t, Unlock(ctx, work), proto.CodeConflict)
	if b, err := os.ReadFile(lock); err != nil || string(b) != "new" {
		t.Fatalf("the new git's lock: %q, %v", b, err)
	}
}
