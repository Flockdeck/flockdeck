package main

import (
	"fmt"
	"time"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/ide/internal/desk"
)

// hostKeeper points the window at the host's page as the host changes, and
// starts the host again when it has gone away, a crash say, with a wait that
// grows while starting it does not bring it back (desk.Keeper). A start that
// fails is said once in a notification, as the window may be closed or show
// a page that can only say it is reconnecting. A host quit from the window's
// menu or Settings is not started again: once the window is closed, the app
// quits too.
type hostKeeper struct {
	keep   *desk.Keeper
	probe  func() (string, bool)
	start  func() (string, error)
	window interface {
		SetURL(string)
		IsOpen() bool
	}
	notify  func(attention.Notice)
	quitApp func()
	// told says the failed start was said, until the host is back.
	told bool
}

// How long the host may be away before it is started again, the first and
// longest waits between starts, how long it must stay up for the wait to
// start afresh, and how long a start may take. failedStart heads what a
// failed start says.
const (
	keepDown    = 10 * time.Second
	keepEvery   = 15 * time.Second
	keepMost    = 5 * time.Minute
	keepSteady  = 2 * time.Minute
	startWait   = 10 * time.Second
	failedStart = "Flockdeck stopped and could not be started again"
)

// newHostKeeper keeps the host of the state directory dir.
func newHostKeeper(dir string, w *appWindow, notify func(attention.Notice), quitApp func()) *hostKeeper {
	return &hostKeeper{
		keep:   &desk.Keeper{Dir: dir, Down: keepDown, Every: keepEvery, Most: keepMost, Steady: keepSteady},
		probe:  func() (string, bool) { return desk.URL(dir) },
		start:  func() (string, error) { return openHost(dir, startWait) },
		window: w, notify: notify, quitApp: quitApp,
	}
}

// step looks at the host now, and reports whether the app is to stop
// keeping it, as it is quitting.
func (k *hostKeeper) step(now time.Time) bool {
	next, ok := k.probe()
	if k.keep.Restart(now, ok) {
		var err error
		if next, err = k.start(); err == nil {
			ok = true
		} else if !k.told {
			k.told = true
			k.notify(attention.Notice{Title: failedStart, Body: err.Error() + ". Flockdeck tries again in " + inWords(k.keep.Waiting()) + "."})
		}
	}
	switch {
	case ok:
		k.told = false
		k.window.SetURL(desk.AppURL(next))
	case k.keep.Quit() && !k.window.IsOpen():
		k.quitApp()
		return true
	}
	return false
}

// inWords is a wait as a notice says it: in seconds under a minute, else in
// whole minutes.
func inWords(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d seconds", int(d.Round(time.Second)/time.Second))
	}
	if m := int(d.Round(time.Minute) / time.Minute); m != 1 {
		return fmt.Sprintf("%d minutes", m)
	}
	return "a minute"
}
