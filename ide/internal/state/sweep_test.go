package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSweepTempsTakesOnlyOldTemporaries(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-2 * time.Hour)
	file := func(rel string, at time.Time) string {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	gone := []string{
		file("keys.json.tmp123456", old),
		file("checks/state.json.tmp99", old),
		file("identity.tmp-42/mldsa", old),
	}
	if err := os.Chtimes(filepath.Join(dir, "identity.tmp-42"), old, old); err != nil {
		t.Fatal(err)
	}
	kept := []string{
		file("keys.json", old),
		file("remote.json.tmp777", time.Now()), // being written
		file("notes.tmp", old),                 // not a temporary of a write
		file("a/b/deep.json.tmp1", old),        // deeper than the state's folders
	}
	if n := SweepTemps(dir, time.Hour); n != 3 {
		t.Errorf("removed %d", n)
	}
	for _, p := range gone {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	for _, p := range kept {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", p)
		}
	}
}
