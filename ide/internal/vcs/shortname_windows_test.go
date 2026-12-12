package vcs

import (
	"testing"

	"golang.org/x/sys/windows"
)

// shortName is path by its 8.3 name, as Windows runners give their temp
// folder, or path itself where the volume keeps no short names.
func shortName(t *testing.T, path string) string {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		return path
	}
	return windows.UTF16ToString(buf[:n])
}
