//go:build unix

package spawn

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pipe left in the checkout has no end to read to, so it gets no hash rather
// than holding up the spawn that asked.
func TestHashDoesNotReadAPipe(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "p"), 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan string, 1)
	go func() { done <- Git{}.Hash(dir, "p") }()
	select {
	case h := <-done:
		if h != "" {
			t.Errorf("a pipe has hash %q", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("hashing a pipe did not return")
	}
}
