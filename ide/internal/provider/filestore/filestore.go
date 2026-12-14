// Package filestore keeps the providers in providers.json in the host's state
// directory, mode 0600. Any process of the same user can read it, Claude
// included, as with keys.json.
package filestore

import (
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
)

// File is providers.json in a directory.
type File struct{ path string }

// In is the providers file in dir.
func In(dir string) File { return File{filepath.Join(dir, "providers.json")} }

// Load reads the providers; a missing file is none, and a damaged one is
// moved aside.
func (f File) Load() ([]provider.Provider, error) {
	var list []provider.Provider
	_, _, err := statefile.Recover(f.path, &list)
	return list, err
}

// Save writes the providers in one step.
func (f File) Save(list []provider.Provider) error {
	return statefile.Save(f.path, list)
}
