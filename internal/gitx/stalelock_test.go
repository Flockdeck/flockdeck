package gitx

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStaleLockOnlyWhenOldAndNoGitRuns(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "index.lock")
	was := gitRunning
	t.Cleanup(func() { gitRunning = was })
	running, known := false, true
	gitRunning = func() (bool, bool) { return running, known }
	if StaleLock(lock) {
		t.Fatal("no lock is no stale lock")
	}
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if StaleLock(lock) {
		t.Fatal("a lock just made is a git's at work")
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if !StaleLock(lock) {
		t.Fatal("an old lock with no git running is stale")
	}
	running = true
	if StaleLock(lock) {
		t.Fatal("a git running may be holding it")
	}
	running, known = false, false
	if StaleLock(lock) {
		t.Fatal("where it cannot be told, it is not stale")
	}
}
