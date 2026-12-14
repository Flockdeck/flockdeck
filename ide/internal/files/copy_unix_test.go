//go:build unix

package files

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A FIFO put where a planned file was is refused at once: opening it does
// not wait for a writer while the copy holds the write lock.
func TestCopyRefusesAFIFOSwappedInForAPlannedFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "a.txt"), 0o644); err != nil {
		t.Skip("no FIFO here:", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	done := make(chan error, 1)
	go func() { done <- copyFile(root, "a.txt", "b.txt", copied{rel: "a.txt", mode: 0o644, size: 1}) }()
	select {
	case err := <-done:
		wantCode(t, err, proto.CodeInvalid)
	case <-time.After(5 * time.Second):
		t.Fatal("the copy waited on the FIFO")
	}
}
