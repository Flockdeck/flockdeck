// Package relaunch decides when the desktop app restarts into the version an
// update put in place. An update replaces the host and the app together and
// restarts the host, but an app left running keeps the old version against
// the new host. The app learns the host's version each time it connects; when
// it differs from its own, it restarts at a quiet moment: at once with its
// window closed, or once the window has gone a while without the focus, so
// nothing is typed into a window that goes away. While the page has unsaved
// edits it waits, open or closed, as they are only in the page. The tray
// offers "Restart to update" until then. It holds no GUI code: the app gives it a Window, a Tray
// and a Restarter.
package relaunch

import (
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// Window is the app's window, as far as a restart cares.
type Window interface {
	IsOpen() bool
	// Focused reports whether the window is open and has the focus.
	Focused() bool
}

// Tray is told whether it offers "Restart to update".
type Tray interface {
	SetRestartPending(bool)
}

// Restarter starts the new version of the app and ends this one. background
// starts it with no window, as the window was closed.
type Restarter interface {
	Restart(hostVersion string, background bool) error
}

// QuietFor is how long the open window goes without the focus before the
// app restarts.
const QuietFor = 2 * time.Minute

// Due reports whether an app of version own, connected to a host of version
// host, is to restart into the version on disk. A build that is not of a
// release, the app's or the host's, never restarts. done is the host version
// this process was started for by an earlier restart: still not matching it,
// the app on disk is not that version, and restarting again would not help.
func Due(own, host, done string) bool {
	if !selfupdate.Parseable(own) || !selfupdate.Parseable(host) {
		return false
	}
	return own != host && host != done
}

// Updater follows the host's version and restarts the app when Due, at a
// quiet moment. Its methods may be called from any goroutine.
type Updater struct {
	own, done string
	window    Window
	tray      Tray
	restarter Restarter

	mu         sync.Mutex
	host       string // the host version to restart for, "" when none
	pending    chan struct{}
	quietSince time.Time
	restarting bool
	unsaved    bool
}

// New returns an Updater for an app of version own, started by an earlier
// restart for the host version done ("" when it was not).
func New(own, done string, w Window, t Tray, r Restarter) *Updater {
	return &Updater{own: own, done: done, window: w, tray: t, restarter: r, pending: make(chan struct{})}
}

// Pending is closed while a restart is due, so that what calls Tick can wait
// on it, and wake for nothing, while none is.
func (u *Updater) Pending() <-chan struct{} {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.pending
}

// HostVersion is told the host's version when the app connects.
func (u *Updater) HostVersion(v string) {
	due := Due(u.own, v, u.done)
	u.mu.Lock()
	changed := (u.host != "") != due
	if due {
		u.host = v
	} else {
		u.host = ""
	}
	if changed && due {
		close(u.pending)
	} else if changed {
		u.pending = make(chan struct{})
	}
	u.quietSince = time.Time{}
	u.mu.Unlock()
	if changed {
		u.tray.SetRestartPending(due)
	}
}

// Unsaved is told whether the page has edits not yet saved. A restart waits
// until it has none, and the quiet moment starts again then.
func (u *Updater) Unsaved(on bool) {
	u.mu.Lock()
	u.unsaved = on
	u.quietSince = time.Time{}
	u.mu.Unlock()
}

// Tick restarts the app if a restart is due and now is a quiet moment. The
// app calls it every few seconds while Pending is closed.
func (u *Updater) Tick(now time.Time) {
	open, focused := u.window.IsOpen(), u.window.Focused()
	u.mu.Lock()
	host := u.host
	switch {
	case host == "" || u.restarting || u.unsaved:
		u.mu.Unlock()
		return
	case focused:
		u.quietSince = time.Time{}
		u.mu.Unlock()
		return
	case open && u.quietSince.IsZero():
		u.quietSince = now
		u.mu.Unlock()
		return
	case open && now.Sub(u.quietSince) < QuietFor:
		u.mu.Unlock()
		return
	}
	u.mu.Unlock()
	u.restart(host, !open)
}

// RestartNow restarts the app at once, as the tray's "Restart to update" asks.
func (u *Updater) RestartNow() {
	u.mu.Lock()
	host := u.host
	u.mu.Unlock()
	if host != "" {
		u.restart(host, !u.window.IsOpen())
	}
}

func (u *Updater) restart(host string, background bool) {
	u.mu.Lock()
	if u.restarting {
		u.mu.Unlock()
		return
	}
	u.restarting = true
	u.mu.Unlock()
	if err := u.restarter.Restart(host, background); err != nil {
		// The tray still offers it, and the next tick tries again.
		u.mu.Lock()
		u.restarting = false
		u.quietSince = time.Time{}
		u.mu.Unlock()
	}
}
