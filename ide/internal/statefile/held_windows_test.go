package statefile_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/internal/heldfile"
)

// A file another program has open, letting nobody else read it, is read once
// that program lets it go, rather than stopping the host's start.
func TestAFileHeldForAMomentIsReadOnceLetGo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(path, []byte(`{"name":"kept"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	// Shared with nobody, as a backup program may open a file.
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	letGo(t, func() { _ = syscall.CloseHandle(h) })
	var got struct{ Name string }
	if found, err := statefile.Load(path, &got); err != nil || !found || got.Name != "kept" {
		t.Errorf("Load = %v, %v, %+v", found, err, got)
	}
}

// A damaged file a virus scanner is reading is moved aside once it is let go,
// rather than stopping the host's start.
func TestADamagedFileHeldForAMomentIsMovedAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "roles.json")
	if err := os.WriteFile(path, []byte(`[{"id":`), 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := heldfile.Hold(path)
	if err != nil {
		t.Fatal(err)
	}
	letGo(t, release)
	var got []any
	if found, aside, err := statefile.Recover(path, &got); err != nil || found || aside == "" {
		t.Errorf("Recover = %v, %q, %v", found, aside, err)
	}
}

// letGo lets a held file go a moment from now, or at the test's end.
func letGo(t *testing.T, release func()) {
	let := time.AfterFunc(100*time.Millisecond, release)
	t.Cleanup(func() {
		if let.Stop() {
			release()
		}
	})
}
