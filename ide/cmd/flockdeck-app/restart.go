package main

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/desk"
)

// The arguments a restart into an update's version starts the app with.
const (
	// afterFlag names the app being replaced, which the new one waits to end:
	// while it runs, starting another only shows its window.
	afterFlag = "--after="
	// updatedFlag names the host version the restart was for.
	updatedFlag = "--updated="
)

// replaceWait is how long a restarted app waits for the one it replaces.
const replaceWait = 30 * time.Second

// startup is what the app was started to do.
type startup struct {
	background bool
	after      int    // the process to wait for, 0 for none
	updated    string // the host version an earlier restart was for
}

func readArgs(args []string) startup {
	var s startup
	for _, a := range args {
		switch {
		case a == background:
			s.background = true
		case strings.HasPrefix(a, afterFlag):
			s.after, _ = strconv.Atoi(strings.TrimPrefix(a, afterFlag))
		case strings.HasPrefix(a, updatedFlag):
			s.updated = strings.TrimPrefix(a, updatedFlag)
		}
	}
	return s
}

// restartArgs are the arguments readArgs reads back as s.
func restartArgs(s startup) []string {
	args := []string{afterFlag + strconv.Itoa(s.after), updatedFlag + s.updated}
	if s.background {
		args = append(args, background)
	}
	return args
}

// selfRestart is the relaunch.Restarter: it starts the program at self, the
// path the app started from, where an update puts the new version, and quits
// this one.
type selfRestart struct {
	self string
	quit func()
}

func (r selfRestart) Restart(hostVersion string, hidden bool) error {
	args := restartArgs(startup{background: hidden, after: os.Getpid(), updated: hostVersion})
	if err := desk.Start(r.self, args...); err != nil {
		return err
	}
	r.quit()
	return nil
}
