package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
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
	return autostart.New(items, autostart.InStateDir(dir), backgroundStart(self)), nil
}

// backgroundStart starts the host in the background with no window. On
// Windows flockdeck is a console program, so the window's program starts it
// there when installed, as it has no console to show.
func backgroundStart(self string) autostart.Command {
	if runtime.GOOS == "windows" {
		if app, ok := realLauncher().findApp(self); ok {
			return autostart.Command{Program: app, Args: []string{"--background"}}
		}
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

const autostartUsage = "usage: flockdeck autostart on|off|status\n"

// autostartCommand is flockdeck autostart: it turns starting at sign-in on
// or off, or says whether it is on.
func autostartCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || !slices.Contains([]string{"on", "off", "status"}, args[0]) {
		fmt.Fprint(stderr, autostartUsage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "flockdeck:", err)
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
