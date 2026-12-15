package main

import (
	"errors"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/redact/redacttest"
)

type fakeHostWindow struct {
	urls []string
	open bool
}

func (w *fakeHostWindow) SetURL(u string) { w.urls = append(w.urls, u) }
func (w *fakeHostWindow) IsOpen() bool    { return w.open }

// A host that crashes is started again; one that cannot be started is said
// once in a notification, with why and when the next try is, not at every
// try; once back, the window goes to its new page and a later failure is
// said again.
func TestAHostThatCannotBeStartedAgainIsSaidOnce(t *testing.T) {
	dir := t.TempDir()
	w := &fakeHostWindow{open: true}
	var notices []attention.Notice
	page, up, startErr, starts := "http://127.0.0.1:5/#t=x", true, error(nil), 0
	k := &hostKeeper{
		keep:  &desk.Keeper{Dir: dir, Down: keepDown, Every: keepEvery, Most: keepMost, Steady: keepSteady},
		probe: func() (string, bool) { return page, up },
		start: func() (string, error) {
			starts++
			if startErr != nil {
				return "", startErr
			}
			page, up = "http://127.0.0.1:6/#t=y", true
			return page, nil
		},
		window: w, notify: func(n attention.Notice) { notices = append(notices, n) },
		quitApp: func() { t.Fatal("quit the app") },
	}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	run := func(d time.Duration) {
		for end := at.Add(d); at.Before(end); at = at.Add(2 * time.Second) {
			k.step(at)
		}
	}
	run(4 * time.Second)
	up, startErr = false, errors.New("Flockdeck did not start; run \"flockdeck serve\" in a terminal to see why")
	run(3 * time.Minute)
	if starts < 3 {
		t.Fatalf("started %d times in three minutes away", starts)
	}
	if len(notices) != 1 || notices[0].Title != failedStart || !strings.Contains(notices[0].Body, "did not start") || !strings.Contains(notices[0].Body, "tries again in 15 seconds") {
		t.Fatalf("notices: %+v", notices)
	}
	startErr = nil
	run(time.Minute)
	if last := w.urls[len(w.urls)-1]; last != desk.AppURL("http://127.0.0.1:6/#t=y") {
		t.Fatalf("the window is on %s", last)
	}
	up, startErr = false, errors.New("still not")
	run(10 * time.Minute)
	if len(notices) != 2 {
		t.Fatalf("a failure after the host was back again was not said: %+v", notices)
	}
}

// A host quit on purpose is not started again, and the app quits once its
// window is closed.
func TestAHostQuitOnPurposeTakesTheAppOnceTheWindowCloses(t *testing.T) {
	dir := t.TempDir()
	if err := desk.MarkQuit(dir); err != nil {
		t.Fatal(err)
	}
	w := &fakeHostWindow{open: true}
	quit := 0
	k := &hostKeeper{
		keep:   &desk.Keeper{Dir: dir, Down: keepDown, Every: keepEvery, Most: keepMost, Steady: keepSteady},
		probe:  func() (string, bool) { return "", false },
		start:  func() (string, error) { t.Fatal("started a host quit on purpose"); return "", nil },
		window: w, notify: func(attention.Notice) {}, quitApp: func() { quit++ },
	}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	if k.step(at) || k.step(at.Add(time.Minute)) || quit != 0 {
		t.Fatal("quit with the window open")
	}
	w.open = false
	if !k.step(at.Add(2*time.Minute)) || quit != 1 {
		t.Fatal("did not quit once the window closed")
	}
}

func TestWaitsAreSaidInWords(t *testing.T) {
	for d, want := range map[time.Duration]string{15 * time.Second: "15 seconds", time.Minute: "a minute", 5 * time.Minute: "5 minutes", 4*time.Minute + 50*time.Second: "5 minutes"} {
		if got := inWords(d); got != want {
			t.Errorf("%v = %q, want %q", d, got, want)
		}
	}
}

// The app's log holds none of the known secrets, the host's token among them.
func TestTheAppsLogHoldsNoSecret(t *testing.T) {
	var out strings.Builder
	logTo(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for _, s := range redacttest.Secrets {
		log.Printf("tray: %s", s.Line)
	}
	redacttest.Leaked(t, out.String())
}
