package main

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
)

type notices []attention.Notice

func (n *notices) Notify(x attention.Notice) { *n = append(*n, x) }
func (n *notices) Withdraw()                 {}

// The first close says the app is still running, where to find it, and how
// to quit; no close after it does, nor after a restart. Quitting is not a
// close to explain, and where the system hides the app's notifications it is
// said the first time they show.
func TestTheFirstCloseSaysTheAppIsStillRunning(t *testing.T) {
	dir := t.TempDir()
	var said notices
	shown := false
	r := newStillRunning(dir, "windows", &said, func() bool { return shown })
	r.closed(false)
	shown = true
	r.closed(true)
	if len(said) != 0 {
		t.Fatalf("said %v with notifications hidden or while quitting", said)
	}
	r.closed(false)
	r.closed(false)
	newStillRunning(dir, "windows", &said, func() bool { return true }).closed(false)
	if len(said) != 1 || said[0].Body != "It stays in the tray to tell you when a session needs you. Quit it from there." {
		t.Errorf("said %+v, want the one notice", said)
	}
	var mac notices
	newStillRunning(t.TempDir(), "darwin", &mac, func() bool { return true }).closed(false)
	if len(mac) != 1 || mac[0].Body != "It stays in the menu bar to tell you when a session needs you. Quit it from there." {
		t.Errorf("on a Mac: %+v", mac)
	}
}
