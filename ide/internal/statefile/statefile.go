// Package statefile reads and writes the host's JSON files in its state
// directory: keys.json, roles.json, sessions.json and the rest.
package statefile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jmwri/flockdeck/internal/store"
)

// ErrDamaged is a file that is there but is not the JSON it should be.
var ErrDamaged = errors.New("damaged")

// Load reads the JSON file at path into v and reports whether it was there.
// A file that is not there leaves v as it is. A file that cannot be parsed is
// ErrDamaged, named but not quoted: the parser's message can quote the file.
func Load(path string, v any) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return true, fmt.Errorf("%s is %w", filepath.Base(path), ErrDamaged)
	}
	return true, nil
}

// Save writes v to path as indented JSON, mode 0600, replacing the file in
// one step so a reader never sees half of it.
func Save(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, data)
}
