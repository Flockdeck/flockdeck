package main

import (
	"fmt"
	"sync"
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
//
// A host that still runs but has not answered for hungAfter cannot be
// replaced, as it holds the lock. The tray then offers to restart it, and a
// notification says so; only the person's yes, to a question that says what
// is running, ends it. Nothing ends it by itself.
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
	// hung finds a hung host that may be ended, end ends it, offer shows or
	// takes away the tray's restart, and confirm asks the person.
	hung    func() (desk.Hung, bool)
	end     func(desk.Hung) error
	offer   func(bool)
	confirm func(question string) bool

	mu sync.Mutex
	// told says the failed start was said, until the host is back.
	told bool
	// silentSince is when the host stopped answering, zero while it answers;
	// answered is the last look it answered.
	silentSince, answered time.Time
	// offered is the hung host the tray offers to restart, nil for none.
	offered *desk.Hung
}

// How long the host may be away before it is started again, the first and
// longest waits between starts, how long it must stay up for the wait to
// start afresh, and how long a start may take. failedStart heads what a
// failed start says. A host silent for hungAfter is offered for a restart.
const (
	keepDown    = 10 * time.Second
	keepEvery   = 15 * time.Second
	keepMost    = 5 * time.Minute
	keepSteady  = 2 * time.Minute
	startWait   = 10 * time.Second
	hungAfter   = 2 * time.Minute
	failedStart = "Flockdeck stopped and could not be started again"
	hungTitle   = "Flockdeck is not answering"
)

// newHostKeeper keeps the host of the state directory dir.
func newHostKeeper(dir string, w *appWindow, notify func(attention.Notice), offer func(bool), confirm func(string) bool, quitApp func()) *hostKeeper {
	return &hostKeeper{
		keep:   &desk.Keeper{Dir: dir, Down: keepDown, Every: keepEvery, Most: keepMost, Steady: keepSteady},
		probe:  func() (string, bool) { return desk.URL(dir) },
		start:  func() (string, error) { return openHost(dir, startWait) },
		window: w, notify: notify, quitApp: quitApp,
		hung:  func() (desk.Hung, bool) { return desk.HungHost(dir) },
		end:   func(h desk.Hung) error { return desk.EndHost(dir, h) },
		offer: offer, confirm: confirm,
	}
}

// How often the keeper looks at the host. Each look reads host.json and asks
// the host to prove it is the one named, which wakes both programs. While the
// app's link to the host is up, the link ends the moment the host does, and
// the keeper looks at once; until then it looks only now and then, for a host
// that hangs with the link open. With no link, or once a look goes
// unanswered, it looks often: to start a host that went soon after it goes,
// and to offer a restart of a hung one hungAfter after it last answered.
const (
	keepLook       = 2 * time.Second
	keepLookLinked = 30 * time.Second
)

// link is the app's connection to the host, as the keeper follows it.
type link interface {
	// linked reports whether the connection is up.
	linked() bool
	// changes has a mark each time it comes up or goes down.
	changes() <-chan struct{}
}

// run looks at the host until step says the app is quitting: after each look,
// once its wait is over or once the link comes up or goes down. now and after
// are its clock.
func (k *hostKeeper) run(l link, now func() time.Time, after func(time.Duration) <-chan time.Time) {
	for !k.step(now()) {
		wait := keepLook
		if l.linked() && k.answering() {
			wait = keepLookLinked
		}
		select {
		case <-after(wait):
		case <-l.changes():
		}
	}
}

// step looks at the host now, and reports whether the app is to stop
// keeping it, as it is quitting.
func (k *hostKeeper) step(now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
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
	k.followSilence(now, ok)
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

// answering says whether the host answered the last look.
func (k *hostKeeper) answering() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.silentSince.IsZero()
}

// followSilence offers a restart of a host silent for hungAfter, once, and
// takes the offer away when it answers. Its silence counts from the last look
// it answered, as it may have stopped just after: up to keepLookLinked
// before, and no further, as a computer that slept between two looks was
// not waiting on the host. k.mu is held.
func (k *hostKeeper) followSilence(now time.Time, ok bool) {
	if ok {
		k.silentSince, k.answered = time.Time{}, now
		if k.offered != nil {
			k.offered = nil
			k.offer(false)
		}
		return
	}
	if k.silentSince.IsZero() {
		k.silentSince = now
		if earliest := now.Add(-keepLookLinked); !k.answered.IsZero() {
			k.silentSince = k.answered
			if k.answered.Before(earliest) {
				k.silentSince = earliest
			}
		}
	}
	if k.offered != nil || now.Sub(k.silentSince) < hungAfter {
		return
	}
	h, found := k.hung()
	if !found {
		return
	}
	k.offered = &h
	k.offer(true)
	k.notify(attention.Notice{Title: hungTitle, Body: "It has not answered for " + inWords(hungAfter) + ". To end it and start it again, choose " + attention.RestartLabel + " in the tray. " + stopping(h.Live)})
}

// stopping says what a restart stops.
func stopping(live int) string {
	switch live {
	case 0:
		return "No session is running."
	case 1:
		return "1 session will stop and resume."
	}
	return fmt.Sprintf("%d sessions will stop and resume.", live)
}

// restart is the tray's Restart Flockdeck: it asks, saying what is running,
// and on a yes ends the hung host and starts a new one. Whatever is said
// goes in a notification, as the window may be closed.
func (k *hostKeeper) restart() {
	k.mu.Lock()
	h := k.offered
	k.mu.Unlock()
	if h == nil {
		return
	}
	if !k.confirm("Flockdeck has not answered for " + inWords(hungAfter) + ". Restarting ends it and starts it again. " + stopping(h.Live)) {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.offered == nil || *k.offered != *h {
		return // it answered, or another took its place, while the question was open
	}
	if err := k.end(*h); err != nil {
		k.notify(attention.Notice{Title: hungTitle, Body: err.Error() + "."})
		return
	}
	k.offered = nil
	k.offer(false)
	next, err := k.start()
	if err != nil {
		k.notify(attention.Notice{Title: failedStart, Body: err.Error() + "."})
		return
	}
	k.silentSince, k.answered, k.told = time.Time{}, time.Time{}, false
	k.window.SetURL(desk.AppURL(next))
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
