package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/update"
)

// fetchAppCommand is run by the launcher, in a process of its own so that it
// outlives it.
const fetchAppCommand = "fetch-app"

// windowDir is where the window is staged and the last try recorded.
func windowDir(dir string) string { return filepath.Join(dir, "app-window") }

// startFetchingApp starts the download of the window this program was
// installed without, if there is a reason to.
func startFetchingApp(dir, self string) {
	if !update.New(update.Options{Current: version}).Released() || !update.WindowDue(windowDir(dir)) {
		return
	}
	// The browser is open already; there is nothing to say if this fails.
	_ = desk.Start(self, fetchAppCommand)
}

func fetchApp(ctx context.Context) int {
	dir, err := state.Dir()
	if err != nil {
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		return 1
	}
	// Beside the program a link points to, where the updater puts the window
	// too.
	if real, err := filepath.EvalSymlinks(self); err == nil {
		self = real
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	u := update.New(update.Options{Dir: windowDir(dir), Current: version, Exe: self})
	if u.FetchWindow(ctx) != nil {
		return 1
	}
	return 0
}
