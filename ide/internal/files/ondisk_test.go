package files

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// What an open gives is refused when it is a device and kept when it is a
// file or folder on disk, whatever name led to it.
func TestADeviceOpenedForAFileIsRefused(t *testing.T) {
	t.Parallel()
	devices := []string{os.DevNull}
	if runtime.GOOS == "windows" {
		devices = append(devices, "CONIN$")
	}
	for _, name := range devices {
		f, err := os.Open(name)
		if err != nil && name == "CONIN$" {
			t.Logf("no console: %v", err) // NUL covers the device path alone
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if kept, err := keptOnDisk(f); !errors.Is(err, errDevice) || kept != nil {
			t.Errorf("%s was kept: %v", name, err)
		}
		if err := f.Close(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("%s was left open: %v", name, err)
		}
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{file, dir} {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		kept, err := keptOnDisk(f)
		if err != nil || kept != f {
			t.Errorf("%s was refused: %v", name, err)
		}
		f.Close()
	}
}
