package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Launcher mode: what running the program with no command does. The old
// app's shortcuts, its PATH entry and its relaunch after an update all start
// "flockdeck" or "flockdeck -C <dir>" and expect a window, so that is what
// they get: the host is started when none runs for this user, and then the
// window (flockdeck-app) or, without one, the browser is opened on it.

// launchArgs tells whether args ask for the launcher: none, or only -C with a
// directory (also -C=dir and --C dir). The directory is accepted for the old
// callers' sake and not used yet. bad is a usage error for a -C without one.
func launchArgs(args []string) (launch bool, dir string, bad error) {
	if len(args) == 0 {
		return true, "", nil
	}
	flag, value, hasValue := strings.Cut(args[0], "=")
	if flag != "-C" && flag != "--C" {
		return false, "", nil
	}
	switch {
	case hasValue && len(args) == 1:
		dir = value
	case !hasValue && len(args) == 2:
		dir = args[1]
	case !hasValue && len(args) == 1:
		return true, "", errors.New("-C needs a directory")
	default:
		return false, "", nil
	}
	if dir == "" {
		return true, "", errors.New("-C needs a directory")
	}
	return true, dir, nil
}

// launcher holds what launching touches outside this process, so that tests
// can stand in for it.
type launcher struct {
	dir       func() (string, error)       // the state directory
	exe       func() (string, error)       // this program
	lookPath  func(string) (string, error) // finds flockdeck-app on PATH
	startApp  func(path string) error      // starts the window, detached
	startHost func(self string) error      // starts the host, detached
	browse    func(url string) error       // opens the default browser
	fetchApp  func(dir, self string)       // gets a missing window for next time
	wait      time.Duration                // how long to wait for a host
	noApp     bool                         // do not look for the window
}

// noOpenEnv, when set, makes the launcher start the host if it must and then
// open nothing: no window and no browser. It is for tests and trials that must
// not put anything on the screen.
const noOpenEnv = "FLOCKDECK_NO_OPEN"

func realLauncher() launcher {
	l := launcher{
		dir: state.Dir, exe: os.Executable, lookPath: exec.LookPath,
		startApp:  func(app string) error { return detached(app) },
		startHost: func(self string) error { return desk.Serve(desk.HostProgram(self)) },
		browse:    openBrowser,
		fetchApp:  startFetchingApp,
		wait:      20 * time.Second,
	}
	if os.Getenv(noOpenEnv) != "" {
		l.startApp = func(string) error { return nil }
		l.browse = func(string) error { return nil }
		// With a window installed the launcher starts only the window, which
		// would start the host; here it is the host that is wanted.
		l.lookPath = func(string) (string, error) { return "", errors.New("not looked for") }
		l.noApp = true
	}
	return l
}

// appName is the window's program.
func appName() string {
	if runtime.GOOS == "windows" {
		return "flockdeck-app.exe"
	}
	return "flockdeck-app"
}

// findApp is the window beside this program (the install directory), or else
// the first on PATH.
func (l launcher) findApp(self string) (string, bool) {
	beside := filepath.Join(filepath.Dir(self), appName())
	if fi, err := os.Stat(beside); err == nil && fi.Mode().IsRegular() {
		return beside, true
	}
	if p, err := l.lookPath(appName()); err == nil {
		return p, true
	}
	return "", false
}

// launch opens Flockdeck. With the window installed it starts that, which
// finds or starts the host itself, so that a host already running for this
// user is attached to and never a second one started. Without it the host is
// found or started here and the browser opened on its page, token included.
func (l launcher) launch(ctx context.Context, stderr io.Writer) int {
	dir, err := l.dir()
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	self, err := l.exe()
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	if app, ok := l.findApp(self); ok && !l.noApp {
		if err := l.startApp(app); err != nil {
			fmt.Fprintln(stderr, "flockdeck: could not open the window:", err)
			return 1
		}
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, l.wait)
	defer cancel()
	url, err := desk.Open(ctx, dir, func() error { return l.startHost(self) })
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	if err := l.browse(url); err != nil {
		// The token is left off: others may read this terminal or its log.
		page, _, _ := strings.Cut(url, "#")
		fmt.Fprintf(stderr, "flockdeck: could not open the browser: %v\nFlockdeck is running at %s\n", err, page)
		return 1
	}
	// No window is installed, so fetch one for next time.
	if !l.noApp && l.fetchApp != nil {
		l.fetchApp(dir, self)
	}
	return 0
}

// detached starts program so that it outlives this process, with no console.
func detached(program string, args ...string) error {
	cmd := exec.Command(program, args...)
	desk.Detach(cmd)
	sysproc.NoWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
