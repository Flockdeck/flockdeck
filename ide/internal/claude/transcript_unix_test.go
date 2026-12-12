//go:build unix

package claude

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A link to a pipe is no conversation, and a search does not wait on it.
func TestASearchDoesNotWaitOnAPipe(t *testing.T) {
	f := newFixture(t)
	f.conversations(t, [2]string{"aaaa", retryTalk})
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}
	name, _ := slug(f.root)
	if err := os.Symlink(pipe, filepath.Join(f.claude, "projects", name, "pppp.jsonl")); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := f.Search(context.Background(), "p", "retry")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the search waited on the pipe")
	}
}
