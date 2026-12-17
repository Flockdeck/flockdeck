package relaunch

import (
	"errors"
	"testing"
	"time"
)

type fakeWindow struct{ open, focused bool }

func (w *fakeWindow) IsOpen() bool  { return w.open }
func (w *fakeWindow) Focused() bool { return w.open && w.focused }

type fakeTray struct{ pending []bool }

func (t *fakeTray) SetRestartPending(on bool) { t.pending = append(t.pending, on) }

type restart struct {
	host       string
	background bool
}

type fakeRestarter struct {
	done []restart
	err  error
}

func (r *fakeRestarter) Restart(host string, background bool) error {
	r.done = append(r.done, restart{host, background})
	return r.err
}

func newUpdater(own, done string, w *fakeWindow) (*Updater, *fakeTray, *fakeRestarter) {
	t, r := &fakeTray{}, &fakeRestarter{}
	return New(own, done, w, t, r), t, r
}

// Only an app and a host of different releases restart, and not again for
// the host version an earlier restart was for.
func TestARestartIsDueOnlyBetweenDifferentReleases(t *testing.T) {
	for _, c := range []struct {
		own, host, done string
		want            bool
	}{
		{"v1.0.13", "v1.0.14", "", true},
		{"v1.0.15", "v1.0.14", "", true},
		{"v1.0.14", "v1.0.14", "", false},
		{"dev", "v1.0.14", "", false},
		{"v1.0.13", "dev", "", false},
		{"v1.0.13", "", "", false},
		{"v1.0.13", "v1.0.14", "v1.0.14", false},
		{"v1.0.13", "v1.0.15", "v1.0.14", true},
	} {
		if got := Due(c.own, c.host, c.done); got != c.want {
			t.Errorf("Due(%q, %q, %q) = %v", c.own, c.host, c.done, got)
		}
	}
}

// With the window closed to the tray, the app restarts into the new version
// at once, with no window.
func TestAClosedWindowRestartsAtOnceInTheBackground(t *testing.T) {
	u, tray, r := newUpdater("v1.0.13", "", &fakeWindow{})
	u.HostVersion("v1.0.14")
	if len(tray.pending) != 1 || !tray.pending[0] {
		t.Fatalf("tray: %v", tray.pending)
	}
	u.Tick(time.Now())
	if len(r.done) != 1 || r.done[0] != (restart{"v1.0.14", true}) {
		t.Fatalf("restarts: %+v", r.done)
	}
	u.Tick(time.Now())
	if len(r.done) != 1 {
		t.Fatalf("restarted twice: %+v", r.done)
	}
}

// An open window restarts only once it has gone QuietFor without the focus;
// taking the focus back starts the wait again.
func TestAnOpenWindowWaitsForAQuietMoment(t *testing.T) {
	w := &fakeWindow{open: true, focused: true}
	u, _, r := newUpdater("v1.0.13", "", w)
	u.HostVersion("v1.0.14")
	at := time.Now()
	u.Tick(at)
	u.Tick(at.Add(time.Hour))
	if len(r.done) != 0 {
		t.Fatalf("restarted while in use: %+v", r.done)
	}
	w.focused = false
	at = at.Add(time.Hour)
	u.Tick(at)
	u.Tick(at.Add(QuietFor - time.Second))
	w.focused = true
	u.Tick(at.Add(QuietFor))
	w.focused = false
	u.Tick(at.Add(QuietFor + time.Second))
	u.Tick(at.Add(2*QuietFor - time.Second))
	if len(r.done) != 0 {
		t.Fatalf("restarted before a quiet moment: %+v", r.done)
	}
	u.Tick(at.Add(2*QuietFor + time.Second))
	if len(r.done) != 1 || r.done[0] != (restart{"v1.0.14", false}) {
		t.Fatalf("restarts: %+v", r.done)
	}
}

// Edits not yet saved are only in the page: the app does not restart while
// there are any, open or closed, and the quiet moment starts again once they
// are saved. The tray's restart, asked for, still goes.
func TestUnsavedEditsHoldARestart(t *testing.T) {
	w := &fakeWindow{open: true}
	u, _, r := newUpdater("v1.0.13", "", w)
	u.HostVersion("v1.0.14")
	at := time.Now()
	u.Tick(at.Add(-time.Hour))
	u.Unsaved(true)
	u.Tick(at)
	u.Tick(at.Add(time.Hour))
	w.open = false
	u.Tick(at.Add(2 * time.Hour))
	if len(r.done) != 0 {
		t.Fatalf("restarted with unsaved edits: %+v", r.done)
	}
	w.open = true
	u.Unsaved(false)
	at = at.Add(3 * time.Hour)
	u.Tick(at)
	u.Tick(at.Add(QuietFor - time.Second))
	if len(r.done) != 0 {
		t.Fatalf("restarted before a quiet moment after saving: %+v", r.done)
	}
	u.Tick(at.Add(QuietFor + time.Second))
	if len(r.done) != 1 {
		t.Fatalf("restarts after saving: %+v", r.done)
	}

	u, _, r = newUpdater("v1.0.13", "", &fakeWindow{open: true})
	u.HostVersion("v1.0.14")
	u.Unsaved(true)
	u.RestartNow()
	if len(r.done) != 1 {
		t.Fatalf("the tray's restart: %+v", r.done)
	}
}

// The same release, a development build, and a second restart for the
// version an earlier one was for, restart nothing and offer nothing.
func TestNothingRestartsWhenNoneIsDue(t *testing.T) {
	for _, c := range []struct{ own, done, host string }{
		{"v1.0.14", "", "v1.0.14"},
		{"dev", "", "v1.0.14"},
		{"v1.0.13", "v1.0.14", "v1.0.14"},
	} {
		u, tray, r := newUpdater(c.own, c.done, &fakeWindow{})
		u.HostVersion(c.host)
		u.Tick(time.Now())
		u.RestartNow()
		if len(r.done) != 0 || len(tray.pending) != 0 {
			t.Errorf("%+v: restarts %+v, tray %v", c, r.done, tray.pending)
		}
	}
}

// The app looks for a quiet moment only while a restart is due: it looked
// every 5 s, 12 times a minute, with no update in sight.
func TestTheAppIsWokenForARestartOnlyWhileOneIsDue(t *testing.T) {
	u, _, _ := newUpdater("v1.0.13", "", &fakeWindow{})
	pending := func() bool {
		select {
		case <-u.Pending():
			return true
		default:
			return false
		}
	}
	for _, c := range []struct {
		host string
		want bool
	}{{"", false}, {"v1.0.13", false}, {"v1.0.14", true}, {"v1.0.14", true}, {"v1.0.13", false}, {"v1.0.15", true}} {
		if c.host != "" {
			u.HostVersion(c.host)
		}
		if got := pending(); got != c.want {
			t.Errorf("with a host of %q: pending %v, want %v", c.host, got, c.want)
		}
	}
}

// The tray's Restart to update restarts at once, the window open or not, and
// a host that is back to the app's version takes the offer away.
func TestTheTrayRestartsAtOnceAndTheOfferGoesWhenNoLongerDue(t *testing.T) {
	u, tray, r := newUpdater("v1.0.13", "", &fakeWindow{open: true, focused: true})
	u.HostVersion("v1.0.14")
	u.RestartNow()
	if len(r.done) != 1 || r.done[0] != (restart{"v1.0.14", false}) {
		t.Fatalf("restarts: %+v", r.done)
	}

	u, tray, r = newUpdater("v1.0.13", "", &fakeWindow{open: true, focused: true})
	u.HostVersion("v1.0.14")
	u.HostVersion("v1.0.14")
	u.HostVersion("v1.0.13")
	u.RestartNow()
	if len(r.done) != 0 || len(tray.pending) != 2 || !tray.pending[0] || tray.pending[1] {
		t.Fatalf("restarts %+v, tray %v", r.done, tray.pending)
	}
}

// A restart that fails to start the new version leaves this one running and
// tries again at the next quiet moment.
func TestAFailedRestartIsTriedAgain(t *testing.T) {
	u, _, r := newUpdater("v1.0.13", "", &fakeWindow{})
	r.err = errors.New("no program")
	u.HostVersion("v1.0.14")
	u.Tick(time.Now())
	r.err = nil
	u.Tick(time.Now())
	if len(r.done) != 2 {
		t.Fatalf("restarts: %+v", r.done)
	}
}
