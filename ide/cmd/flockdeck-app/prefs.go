package main

import (
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
)

// prefsFile keeps the window's notification settings in the state directory,
// for when the app runs with no window, as it does after sign-in.
type prefsFile struct{ path string }

func newPrefsFile(dir string) prefsFile {
	return prefsFile{filepath.Join(dir, "app-notifications.json")}
}

// load is the settings kept, or the defaults when there are none. A damaged
// file is moved aside, so that the next save does not write over it.
func (f prefsFile) load() attention.Prefs {
	p := attention.DefaultPrefs
	if found, _, err := statefile.Recover(f.path, &p); err != nil || !found {
		return attention.DefaultPrefs
	}
	return p
}

func (f prefsFile) save(p attention.Prefs) error { return statefile.Save(f.path, p) }
