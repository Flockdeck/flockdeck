//go:build windows

package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/heldfile"
)

// hold holds the file at path, as a virus scanner or another editor may, for
// the time given or until the test ends.
func hold(t *testing.T, path string, d time.Duration) {
	t.Helper()
	release, err := heldfile.Hold(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-time.After(d):
		case <-done:
		}
		release()
	}()
	t.Cleanup(func() { close(done) })
}

// A move and a delete of a file another program holds for a moment go
// through once it lets go: Windows refused both at once.
func TestAMoveAndADeleteWaitOutAMomentsHold(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"moved.txt", "deleted.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		hold(t, filepath.Join(dir, name), 300*time.Millisecond)
	}
	if err := Rename(dir, "moved.txt", "there.txt"); err != nil {
		t.Fatal(err)
	}
	if err := Delete(dir, "deleted.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "there.txt")); err != nil {
		t.Error(err)
	}
}

// A file held past what is waited for is refused with its likely cause, and
// is left as it was.
func TestADeleteOfAFileHeldLongerSaysWhy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "held.txt")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	hold(t, path, time.Minute)
	err := Delete(dir, "held.txt")
	if err == nil || !strings.Contains(err.Error(), heldfile.Why) {
		t.Fatalf("delete gave %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the file went: %v", err)
	}
}
