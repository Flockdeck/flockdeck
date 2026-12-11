package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// With the systemd user unit enabled, it alone starts the host: no XDG entry
// is written beside it, one left from before is removed, the setting reads as
// on, and turning it off says how to turn the unit off.
func TestTheSystemdUnitAloneStartsTheHost(t *testing.T) {
	config := t.TempDir()
	u := Linux(config)
	u.Wants = u.Wants[:1] // the real /etc is not this test's
	entry := u.Entry.(File)
	cmd := Command{Program: "/usr/bin/flockdeck", Args: []string{"start"}}
	a := New(u, InStateDir(t.TempDir()), cmd)

	// No unit: the entry starts it.
	if err := a.FirstStart(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry.Path); err != nil {
		t.Fatal("no entry without the unit:", err)
	}

	// systemctl --user enable flockdeck links the unit into default.target.wants.
	if err := os.MkdirAll(u.Wants[0], 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(u.Wants[0], "flockdeck.service"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.Set(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the entry stayed beside the unit:", err)
	}
	if !on(t, a) {
		t.Error("the unit starts the host, but the setting reads as off")
	}
	if err := a.Set(false); !errors.Is(err, ErrUnitStarts) {
		t.Errorf("turning it off with the unit enabled = %v", err)
	}
}
