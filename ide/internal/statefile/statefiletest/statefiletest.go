// Package statefiletest damages a state file for a test, and checks that the
// code that opens it moved it aside rather than stop.
package statefiletest

import (
	"os"
	"path/filepath"
	"testing"
)

// Damage writes a file at path that is not JSON, and returns a check that it
// was then moved aside, kept, as statefile.Recover does.
func Damage(t *testing.T, path string) (movedAside func()) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s is still there", filepath.Base(path))
		}
		kept, _ := filepath.Glob(path + ".damaged-*")
		if len(kept) != 1 {
			t.Fatalf("%s was not moved aside: %v", filepath.Base(path), kept)
		}
		if b, err := os.ReadFile(kept[0]); err != nil || string(b) != "{" {
			t.Errorf("the damaged file was not kept as it was: %q %v", b, err)
		}
	}
}
