package main

import (
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
)

// A damaged settings file gives the defaults and is kept aside rather than
// written over by the next save.
func TestDamagedNotificationSettingsAreKeptAside(t *testing.T) {
	f := newPrefsFile(t.TempDir())
	movedAside := statefiletest.Damage(t, f.path)
	if got := f.load(); got != attention.DefaultPrefs {
		t.Errorf("got %+v, want the defaults", got)
	}
	movedAside()
	if err := f.save(attention.DefaultPrefs); err != nil {
		t.Fatal(err)
	}
	if kept, _ := filepath.Glob(f.path + ".damaged-*"); len(kept) != 1 {
		t.Errorf("the save took the damaged file: %v", kept)
	}
}
