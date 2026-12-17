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
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/heldfile"
	"github.com/jmwri/flockdeck/internal/store"
)

// ErrDamaged is a file that is there but is not the JSON it should be.
var ErrDamaged = errors.New("damaged")

// Load reads the JSON file at path into v and reports whether it was there.
// A file that is not there leaves v as it is. A file that cannot be parsed is
// ErrDamaged, named but not quoted: the parser's message can quote the file.
// A file another program holds open for a moment is waited for, as a save
// waits for it: at start, one refused read would stop the host.
func Load(path string, v any) (bool, error) {
	var data []byte
	err := heldfile.Retry(func() (err error) {
		data, err = os.ReadFile(path)
		return err
	})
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

// Recover is Load for a file the host can start without. A damaged one is
// moved aside to <name>.damaged-<time> beside it, kept for the person to look
// at, and v is left empty as for a file that is not there, so the host starts
// and the next save does not write over what was there. found is as for Load,
// and false for a file moved aside; aside is where it went. Only a file that
// cannot be read, or moved aside, is an error.
func Recover(path string, v any) (found bool, aside string, err error) {
	found, err = Load(path, v)
	if !errors.Is(err, ErrDamaged) {
		return found, "", err
	}
	reflect.ValueOf(v).Elem().SetZero()
	aside, err = MoveAside(path)
	return false, aside, err
}

// damagedTag goes between a damaged file's name and the time it was moved aside.
const damagedTag = ".damaged-"

// MoveAside renames a damaged file to <name>.damaged-<time> beside it and
// returns the new path, for a caller that found the damage after Load.
func MoveAside(path string) (string, error) {
	aside := path + damagedTag + time.Now().UTC().Format("20060102-150405.000")
	if err := heldfile.Retry(func() error { return os.Rename(path, aside) }); err != nil {
		return "", fmt.Errorf("%s is damaged and could not be moved aside: %w", filepath.Base(path), err)
	}
	setAsideMu.Lock()
	setAside = append(setAside, aside)
	setAsideMu.Unlock()
	return aside, nil
}

var (
	setAsideMu sync.Mutex
	setAside   []string
)

// SetAside is every file Recover has moved aside since the host started, for
// its log.
func SetAside() []string {
	setAsideMu.Lock()
	defer setAsideMu.Unlock()
	return slices.Clone(setAside)
}

// Damaged lists the files moved aside in dir and the folders in it, by any
// host since, for the doctor to name.
func Damaged(dir string) ([]string, error) {
	var all []string
	for _, pattern := range []string{"*" + damagedTag + "*", filepath.Join("*", "*"+damagedTag+"*")} {
		found, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
	}
	return all, nil
}

// Original is the file a file moved aside was, by its path.
func Original(aside string) string {
	if i := strings.LastIndex(aside, damagedTag); i >= 0 {
		return aside[:i]
	}
	return aside
}
