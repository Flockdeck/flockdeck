package main

import (
	"log"
	"sync"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
)

// stillRunning says, the first time the window is closed, that the app has
// not quit: it stays in the tray, or the menu bar on a Mac, to tell of the
// sessions that need you. It says so once, ever, and only where the system
// shows the app's notifications.
type stillRunning struct {
	notifier attention.Notifier
	// notifying reports whether the system shows the app's notifications.
	notifying func() bool
	told      keptFile[bool]
	where     string

	once sync.Mutex
}

func newStillRunning(dir, goos string, n attention.Notifier, notifying func() bool) *stillRunning {
	where := "the tray"
	if goos == "darwin" {
		where = "the menu bar"
	}
	return &stillRunning{notifier: n, notifying: notifying, told: newKeptFile(dir, "app-told-still-running.json", false), where: where}
}

// closed is told the window closed. quitting is whether the app, or the
// host with it, is on its way out, when there is nothing to say.
func (r *stillRunning) closed(quitting bool) {
	r.once.Lock()
	defer r.once.Unlock()
	if quitting || !r.notifying() || r.told.load() {
		return
	}
	r.notifier.Notify(attention.Notice{
		Title: "Flockdeck is still running",
		Body:  "It stays in " + r.where + " to tell you when a session needs you. Quit it from there.",
	})
	if err := r.told.save(true); err != nil {
		log.Printf("still running: %v", err)
	}
}
