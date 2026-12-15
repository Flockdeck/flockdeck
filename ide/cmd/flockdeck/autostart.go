package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/jmwri/flockdeck/ide/internal/autostart"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/update"
)

// loginItems is where this computer keeps what starts at sign-in. The tests
// put it in their own folder, so that none changes the real one.
var loginItems = autostart.System

// openAutostart is the sign-in setting for the state directory dir, starting
// self in the background.
func openAutostart(dir, self string) (*autostart.Autostart, error) {
	items, err := loginItems()
	if err != nil {
		return nil, err
	}
	return autostart.New(items, autostart.InStateDir(dir), backgroundStart(self, signInApp)), nil
}

// signInApp is the desktop app sign-in starts: only where Flockdeck installs
// it, never one found on PATH, which runs at every sign-in from then on.
func signInApp(self string) (string, bool) { return installedApp(self, standardApps()) }

// backgroundStart starts Flockdeck in the background with no window. Where
// the desktop app is installed it starts that, which starts the host and
// shows the tray icon, and on Windows has no console to show; with the host
// alone, as from the CLI install, the host starts by itself. The systemd user
// unit on Linux, when enabled, starts the host alone in place of this, as a
// service.
func backgroundStart(self string, findApp func(self string) (string, bool)) autostart.Command {
	if app, ok := findApp(self); ok {
		return autostart.Command{Program: app, Args: []string{"--background"}}
	}
	return autostart.Command{Program: self, Args: []string{"start"}}
}

// addsItself reports whether self, stamped version, adds itself to what
// starts at sign-in when it starts. Only a release does: a developer's own
// build would use up the first start, so the release installed after it was
// never added, and would leave an entry pointing into a checkout.
func addsItself(self, version string) bool {
	return update.New(update.Options{Current: version}).Released() && !built(self)
}

// built reports whether self was built for a run rather than installed: go run
// and go test build into the temp folder. Such a program is not added at its
// first start, since it is gone by the next sign-in.
func built(self string) bool {
	rel, err := filepath.Rel(os.TempDir(), self)
	return err == nil && filepath.IsLocal(rel)
}

const autostartUsage = `usage: flockdeck autostart on|off|status

  on       start Flockdeck in the background when you sign in
  off      do not start it at sign-in
  status   say whether it starts at sign-in
`

// autostartCommand is flockdeck autostart: it turns starting at sign-in on
// or off, or says whether it is on.
func autostartCommand(args []string, stdout, stderr io.Writer) int {
	if help(args, stdout, nil, autostartUsage) {
		return exitOK
	}
	if len(args) != 1 || !slices.Contains([]string{"on", "off", "status"}, args[0]) {
		return usageError(stderr, "autostart", "autostart takes one of on, off or status")
	}
	fail := func(err error) int {
		sayError(stderr, err)
		return 1
	}
	dir, err := state.Dir()
	if err != nil {
		return fail(err)
	}
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	a, err := openAutostart(dir, self)
	if err != nil {
		return fail(err)
	}
	if args[0] != "status" {
		if err := a.Set(args[0] == "on"); err != nil {
			return fail(err)
		}
	}
	on, err := a.On()
	if err != nil {
		return fail(err)
	}
	if on {
		fmt.Fprintln(stdout, "Flockdeck starts in the background when you sign in.")
	} else {
		fmt.Fprintln(stdout, "Flockdeck does not start when you sign in.")
	}
	return 0
}
