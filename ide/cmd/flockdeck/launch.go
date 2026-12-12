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

	"github.com/jmwri/flockdeck/ide/internal/account"
	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/state"
)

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
	// display says whether a window or a browser can be shown here; nil is
	// yes.
	display func() bool
	// browseWait is how long to wait to hear that the browser failed to
	// open; 0 is openWait.
	browseWait time.Duration
}

// hasDisplay is false on Linux and the BSDs with no X or Wayland display: a
// shell over SSH, or a server. Windows and macOS always have one.
func hasDisplay() bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return true
	}
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// noOpenEnv, when set, makes the launcher start the host if it must and then
// open nothing: no window and no browser. It is for tests and trials that must
// not put anything on the screen.
const noOpenEnv = "FLOCKDECK_NO_OPEN"

func realLauncher() launcher {
	l := launcher{
		dir: state.Dir, exe: os.Executable, lookPath: exec.LookPath,
		startApp:  func(app string) error { return desk.Start(app) },
		startHost: func(self string) error { return desk.Serve(desk.HostProgram(self)) },
		browse:    openBrowser,
		fetchApp:  startFetchingApp,
		wait:      20 * time.Second,
		display:   hasDisplay,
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

// openWait is how long openPage waits to hear that an opener failed. xdg-open
// can stay for as long as the browser it started.
const openWait = 5 * time.Second

// openPage opens a page for someone using the host from this computer.
func openPage(browse func(url string) error) func(url string) error {
	return func(url string) error {
		if os.Getenv(noOpenEnv) != "" {
			return account.ErrOpeningOff
		}
		return openWithin(browse, url, openWait)
	}
}

// openWithin is browse's error if it returns within wait, else nil: an opener
// still running then has started the browser.
func openWithin(browse func(url string) error, url string, wait time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- browse(url) }()
	select {
	case err := <-done:
		return err
	case <-time.After(wait):
		return nil
	}
}

// appName is the window's program.
func appName() string {
	if runtime.GOOS == "windows" {
		return "flockdeck-app.exe"
	}
	return "flockdeck-app"
}

// findApp is the window beside this program or the one it links to
// (installedApp), or else the first on PATH.
func (l launcher) findApp(self string) (string, bool) {
	if app, ok := installedApp(self, nil); ok {
		return app, true
	}
	if p, err := l.lookPath(appName()); err == nil {
		return p, true
	}
	return "", false
}

// installedApp is the window beside this program (the install directory);
// where this program is a link, as ~/.local/bin/flockdeck to the host inside
// Flockdeck.app, beside the program it links to; or else the first of
// standard that is there.
func installedApp(self string, standard []string) (string, bool) {
	var places []string
	dirs := []string{filepath.Dir(self)}
	if real, err := filepath.EvalSymlinks(self); err == nil && filepath.Dir(real) != dirs[0] {
		dirs = append(dirs, filepath.Dir(real))
	}
	for _, dir := range dirs {
		places = append(places, filepath.Join(dir, appName()))
	}
	for _, p := range append(places, standard...) {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p, true
		}
	}
	return "", false
}

// standardApps are where the install scripts put the window: install.ps1's
// folder on Windows, Flockdeck.app in the user's or the system's Applications
// on macOS, and ~/.local/bin elsewhere.
func standardApps() []string {
	home, _ := os.UserHomeDir()
	var apps []string
	switch runtime.GOOS {
	case "windows":
		if local := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(local) {
			apps = append(apps, filepath.Join(local, "Programs", "flockdeck", appName()))
		}
	case "darwin":
		inBundle := filepath.Join("Flockdeck.app", "Contents", "MacOS", appName())
		if filepath.IsAbs(home) {
			apps = append(apps, filepath.Join(home, "Applications", inBundle))
		}
		apps = append(apps, filepath.Join("/Applications", inBundle))
	default:
		if filepath.IsAbs(home) {
			apps = append(apps, filepath.Join(home, ".local", "bin", appName()))
		}
	}
	return apps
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
	shown := l.display == nil || l.display()
	if app, ok := l.findApp(self); ok && !l.noApp && shown {
		if err := l.startApp(app); err != nil {
			fmt.Fprintln(stderr, "flockdeck: could not open the window:", err)
			return 1
		}
		return 0
	}
	// FLOCKDECK_NO_OPEN asks for the host and nothing on screen, which a
	// shell with no display can give.
	if !shown && !l.noApp {
		// A window started here would fail where nobody sees it, and so would
		// a browser. A host started for it could only be reached with the
		// token in host.json, so none is started.
		fmt.Fprintln(stderr, "flockdeck: there is no display here, so no window or browser can be opened.\n"+
			"Run flockdeck serve to start the host in this shell; it prints the address to open.\n"+
			"To use it from another device, see flockdeck remote.")
		return 1
	}
	url, err := l.host(ctx, dir, self)
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	wait := l.browseWait
	if wait == 0 {
		wait = openWait
	}
	// xdg-open can stay until the browser it started closes; the launcher
	// does not wait for that.
	if err := openWithin(l.browse, url, wait); err != nil {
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

// host is the running host's page, starting the host first when there is none.
func (l launcher) host(ctx context.Context, dir, self string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, l.wait)
	defer cancel()
	return desk.Open(ctx, dir, func() error { return l.startHost(self) })
}

// background is flockdeck start: it starts the host in the background when
// none is running, and opens nothing. It is what starts the host at sign-in.
func (l launcher) background(ctx context.Context, stderr io.Writer) int {
	dir, err := l.dir()
	if err == nil {
		var self string
		if self, err = l.exe(); err == nil {
			_, err = l.host(ctx, dir, self)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	return 0
}
