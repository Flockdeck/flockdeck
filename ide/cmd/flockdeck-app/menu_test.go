package main

import (
	"runtime"
	"testing"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
)

// A session's name shows in the tray menu as written: the marks a system's
// menu reads as the letter to underline are doubled, and only there.
func TestATrayMenuShowsANameAsWritten(t *testing.T) {
	for _, c := range []struct{ goos, label, want string }{
		{"windows", "R&D and fix_login", "R&&D and fix_login"},
		{"linux", "R&D and fix_login", "R&D and fix__login"},
		{"darwin", "R&D and fix_login", "R&D and fix_login"},
	} {
		if got := menuText(c.goos, c.label); got != c.want {
			t.Errorf("%s: %q, want %q", c.goos, got, c.want)
		}
	}
}

// The tray's menu is built with menuText, for every kind of item that shows a label.
func TestTheTrayMenuUsesMenuText(t *testing.T) {
	name := "R&D fix_login"
	m := trayMenu([]attention.Item{
		{Kind: attention.Heading, Label: name},
		{Kind: attention.Action, Label: name, Choose: func() {}},
		{Kind: attention.Check, Label: name, Choose: func() {}},
	})
	for i := range 3 {
		if got, want := m.ItemAt(i).Label(), menuText(runtime.GOOS, name); got != want {
			t.Errorf("item %d: %q, want %q", i, got, want)
		}
	}
}
