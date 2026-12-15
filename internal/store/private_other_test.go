//go:build !windows

package store

import (
	"os"
	"testing"
)

// A state folder group or other can open is not private, and is narrowed to
// 0700.
func TestAStateFolderOthersCanReadIsNarrowed(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if private, err := Private(dir); err != nil || private {
		t.Fatalf("at 0755: private %t, %v", private, err)
	}
	makePrivate(dir)
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("after narrowing: %v, %v", fi.Mode(), err)
	}
}
