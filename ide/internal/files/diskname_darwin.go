//go:build darwin

package files

import (
	"os"
	"path/filepath"
	"strings"
)

// diskName is the name the entry name of the folder dir has on disk. A file
// system that ignores case, as macOS's does by default, finds name in any
// case, so the folder is read for the entry that is the same file.
func diskName(dir, name string) (string, error) {
	want, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.Name() == name {
			return name, nil
		}
	}
	for _, e := range entries {
		if !strings.EqualFold(e.Name(), name) {
			continue
		}
		if fi, err := os.Lstat(filepath.Join(dir, e.Name())); err == nil && os.SameFile(fi, want) {
			return e.Name(), nil
		}
	}
	return name, nil
}
