package vcs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A file in the checkout that a virus scanner or an editor has open for a
// moment is waited out: on Windows the rename over it is refused until the
// handle closes, and the write used to be lost.
func TestAHeldFileIsReplacedOnceItIsLetGo(t *testing.T) {
	dir := t.TempDir()
	name := "a.txt"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	held, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		held.Close()
	}()
	if err := replaceFile(root, name, []byte("new\n"), 0o644); err != nil {
		t.Fatalf("the write was lost to a held file: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != "new\n" {
		t.Errorf("%q %v", b, err)
	}
}
