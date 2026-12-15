//go:build windows

package heldfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// heldFile is a file in a folder of its own, held as Hold holds it until
// after: released then, or at the test's end.
func heldFile(t *testing.T, after time.Duration) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "held.txt")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := Hold(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-time.After(after):
		case <-done:
		}
		release()
	}()
	t.Cleanup(func() { close(done) })
	return path
}

// A delete and a rename of a file another program holds for a moment go
// through once it lets go; Windows refuses both while it holds it.
func TestAChangeWaitsOutAMomentsHold(t *testing.T) {
	for name, change := range map[string]func(string) error{
		"delete": os.Remove,
		"rename": func(p string) error { return os.Rename(p, p+".moved") },
	} {
		t.Run(name, func(t *testing.T) {
			path := heldFile(t, 300*time.Millisecond)
			if err := change(path); !Is(err) {
				t.Fatalf("held, the %s gave %v", name, err)
			}
			if err := Retry(func() error { return change(path) }); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A file held past the budget is refused once the budget is spent, with an
// error Is knows, and no later.
func TestAHoldPastTheBudgetIsRefused(t *testing.T) {
	path := heldFile(t, time.Minute)
	start := time.Now()
	err := Retry(func() error { return os.Remove(path) })
	if !Is(err) {
		t.Fatalf("gave %v", err)
	}
	if took := time.Since(start); took < Budget || took > 3*Budget {
		t.Errorf("gave up after %v", took)
	}
}

// A failure that is not a hold comes back at once.
func TestOtherFailuresAreNotWaitedOut(t *testing.T) {
	start := time.Now()
	err := Retry(func() error { return os.Remove(filepath.Join(t.TempDir(), "missing")) })
	if !errors.Is(err, fs.ErrNotExist) || time.Since(start) > Budget/2 {
		t.Fatalf("gave %v after %v", err, time.Since(start))
	}
}
