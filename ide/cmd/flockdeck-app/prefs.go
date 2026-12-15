package main

import (
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
)

// keptFile is something the app keeps in the state directory, for the next
// time it runs: with no window, as after sign-in, or after a restart. With no
// state directory nothing is kept.
type keptFile[T any] struct {
	path string
	def  T
}

func newKeptFile[T any](dir, name string, def T) keptFile[T] {
	if dir == "" {
		return keptFile[T]{def: def}
	}
	return keptFile[T]{path: filepath.Join(dir, name), def: def}
}

// newPrefsFile keeps the window's notification settings.
func newPrefsFile(dir string) keptFile[attention.Prefs] {
	return newKeptFile(dir, "app-notifications.json", attention.DefaultPrefs)
}

// load is what was kept, or the default when nothing was. A damaged file is
// moved aside, so that the next save does not write over it.
func (f keptFile[T]) load() T {
	if f.path == "" {
		return f.def
	}
	v := f.def
	if found, _, err := statefile.Recover(f.path, &v); err != nil || !found {
		return f.def
	}
	return v
}

func (f keptFile[T]) save(v T) error {
	if f.path == "" {
		return nil
	}
	return statefile.Save(f.path, v)
}
