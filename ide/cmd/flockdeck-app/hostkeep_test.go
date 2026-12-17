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
		hung:    func() (desk.Hung, bool) { return desk.Hung{}, false },
		offer:   func(bool) {},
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
		hung:  func() (desk.Hung, bool) { return desk.Hung{}, false },
		offer: func(bool) {},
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

// hungRig is a keeper over a host that holds on but does not answer, with
// every part a fake: nothing real is probed, ended or started.
type hungRig struct {
	k         *hostKeeper
	w         *fakeHostWindow
	answers   bool
	notices   []attention.Notice
	offers    []bool
	ended     []desk.Hung
	starts    int
	yes       bool
	asked     []string
	at        time.Time
	duringAsk func()
}

func newHungRig(t *testing.T) *hungRig {
	r := &hungRig{w: &fakeHostWindow{open: true}, at: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
	r.k = &hostKeeper{
		keep:    &desk.Keeper{Dir: t.TempDir(), Down: keepDown, Every: keepEvery, Most: keepMost, Steady: keepSteady},
		probe:   func() (string, bool) { return "http://127.0.0.1:5/#t=x", r.answers },
		start:   func() (string, error) { r.starts++; return "", errors.New("Flockdeck did not start") },
		window:  r.w,
		notify:  func(n attention.Notice) { r.notices = append(r.notices, n) },
		quitApp: func() { t.Fatal("quit the app") },
		hung:    func() (desk.Hung, bool) { return desk.Hung{PID: 4242, Live: 3}, true },
		end:     func(h desk.Hung) error { r.ended = append(r.ended, h); return nil },
		offer:   func(on bool) { r.offers = append(r.offers, on) },
		confirm: func(q string) bool {
			r.asked = append(r.asked, q)
			if r.duringAsk != nil {
				r.duringAsk()
			}
			return r.yes
		},
	}
	return r
}

func (r *hungRig) run(d time.Duration) {
	for end := r.at.Add(d); r.at.Before(end); r.at = r.at.Add(2 * time.Second) {
		r.k.step(r.at)
	}
}

func (r *hungRig) noticed(title string) int {
	n := 0
	for _, x := range r.notices {
		if x.Title == title {
			n++
		}
	}
	return n
}

// A host silent for two minutes is offered for a restart, said once with
// what a restart stops, and never ended by itself however long it stays.
func TestAHungHostIsOfferedAndNeverEndedByItself(t *testing.T) {
	r := newHungRig(t)
	r.run(hungAfter - 4*time.Second)
	if len(r.offers) != 0 {
		t.Fatal("offered before two minutes")
	}
	r.run(time.Hour)
	if len(r.offers) != 1 || !r.offers[0] || r.noticed(hungTitle) != 1 {
		t.Fatalf("offers %v, notices %+v", r.offers, r.notices)
	}
	for _, n := range r.notices {
		if n.Title == hungTitle && (!strings.Contains(n.Body, "3 sessions will stop and resume") || !strings.Contains(n.Body, attention.RestartLabel)) {
			t.Errorf("the notice says %q", n.Body)
		}
	}
	if len(r.ended) != 0 || len(r.asked) != 0 {
		t.Fatalf("ended %v, asked %v without the person", r.ended, r.asked)
	}
	r.answers = true
	r.run(4 * time.Second)
	if r.offers[len(r.offers)-1] {
		t.Fatal("the offer stayed once the host answered")
	}
	r.k.restart()
	if len(r.asked) != 0 {
		t.Fatal("asked to restart a host that answers")
	}
}

// Chosen, the restart asks first, saying what stops; a no ends nothing, a
// yes ends the hung host and starts a new one, whose page the window shows.
func TestARestartAsksThenEndsAndStarts(t *testing.T) {
	r := newHungRig(t)
	r.run(hungAfter + 4*time.Second)
	r.k.restart()
	if len(r.asked) != 1 || !strings.Contains(r.asked[0], "3 sessions will stop and resume") || len(r.ended) != 0 {
		t.Fatalf("asked %q, ended %v", r.asked, r.ended)
	}
	r.yes = true
	starts := r.starts
	r.k.start = func() (string, error) { r.starts++; r.answers = true; return "http://127.0.0.1:7/#t=new", nil }
	r.k.restart()
	if len(r.ended) != 1 || r.ended[0] != (desk.Hung{PID: 4242, Live: 3}) || r.starts != starts+1 {
		t.Fatalf("ended %v, started %d", r.ended, r.starts-starts)
	}
	if last := r.w.urls[len(r.w.urls)-1]; last != desk.AppURL("http://127.0.0.1:7/#t=new") || r.offers[len(r.offers)-1] {
		t.Fatalf("window on %s, offers %v", last, r.offers)
	}
}

// A host that answers again while the question is open is not ended.
func TestAHostThatAnswersWhileAskedIsNotEnded(t *testing.T) {
	r := newHungRig(t)
	r.run(hungAfter + 4*time.Second)
	r.yes = true
	r.duringAsk = func() { r.answers = true; r.run(2 * time.Second) }
	r.k.restart()
	if len(r.ended) != 0 {
		t.Fatalf("ended %v", r.ended)
	}
}

// One that could not be ended is said, and stays offered.
func TestAHostThatCouldNotBeEndedIsSaid(t *testing.T) {
	r := newHungRig(t)
	r.run(hungAfter + 4*time.Second)
	r.yes = true
	r.k.end = func(desk.Hung) error { return errors.New("Flockdeck (process 4242) did not end") }
	r.k.restart()
	if r.noticed(hungTitle) != 2 || !r.offers[len(r.offers)-1] {
		t.Fatalf("notices %+v, offers %v", r.notices, r.offers)
	}
}

func TestWhatARestartStopsIsSaid(t *testing.T) {
	for live, want := range map[int]string{0: "No session is running.", 1: "1 session will stop and resume.", 4: "4 sessions will stop and resume."} {
		if got := stopping(live); got != want {
			t.Errorf("%d: %q", live, got)
		}
	}
}

type testLink struct {
	up    bool
	marks chan struct{}
}

func (l *testLink) linked() bool             { return l.up }
func (l *testLink) changes() <-chan struct{} { return l.marks }

// Each look at the host wakes both programs. The keeper looks every 2 s while
// the app has no link to the host, and twice a minute while it has one, whose
// end says the host went: then it looks again at once.
func TestTheKeeperLooksSeldomWhileTheAppIsLinked(t *testing.T) {
	dir := t.TempDir()
	w := &fakeHostWindow{open: true}
	looks, up := 0, true
	k := &hostKeeper{
		keep:    &desk.Keeper{Dir: dir, Down: keepDown, Every: keepEvery, Most: keepMost, Steady: keepSteady},
		probe:   func() (string, bool) { looks++; return "http://127.0.0.1:5/#t=x", up },
		start:   func() (string, error) { return "", errors.New("not started in a test") },
		window:  w,
		notify:  func(attention.Notice) {},
		quitApp: func() {},
		hung:    func() (desk.Hung, bool) { return desk.Hung{}, false },
		offer:   func(bool) {},
	}
	l := &testLink{marks: make(chan struct{}, 1)}
	waits, wake, done := make(chan time.Duration), make(chan time.Time), make(chan struct{})
	go func() {
		defer close(done)
		k.run(l, time.Now, func(d time.Duration) <-chan time.Time { waits <- d; return wake })
	}()
	// The looks in a minute. Between minutes the keeper waits, and what it is
	// told of the link is changed only then.
	<-waits
	perMinute := func() int {
		n := 0
		for spent := time.Duration(0); spent < time.Minute; n++ {
			wake <- time.Time{}
			spent += <-waits
		}
		return n
	}
	if n := perMinute(); n != 30 {
		t.Errorf("looked %d times a minute with no link, want 30", n)
	}
	l.up = true
	if n := perMinute(); n != 2 {
		t.Errorf("looked %d times a minute while linked, want 2", n)
	}
	before := looks
	l.up = false
	l.marks <- struct{}{}
	if <-waits; looks != before+1 {
		t.Fatalf("the link went and the keeper looked %d times, want once at once", looks-before)
	}
	// A host quit on purpose, with the window closed, ends the keeping.
	up, w.open = false, false
	if err := desk.MarkQuit(dir); err != nil {
		t.Fatal(err)
	}
	wake <- time.Time{}
	<-done
}

// A host that hangs keeps the app's link open, so the keeper, on its slow
// look while linked, may see it only a slow look later. Its silence counts
// from the last look it answered, and once a look goes unanswered the keeper
// looks often again: the restart is offered hungAfter after the hang, give or
// take one fast look.
func TestAHungHostIsOfferedForARestartAboutHungAfterItHangs(t *testing.T) {
	dir := t.TempDir()
	w := &fakeHostWindow{open: true}
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	var hang, offered time.Time
	var waitsSilent []time.Duration
	k := &hostKeeper{
		keep: &desk.Keeper{Dir: dir, Down: keepDown, Every: keepEvery, Most: keepMost, Steady: keepSteady},
		probe: func() (string, bool) {
			if hang.IsZero() && at.Sub(time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)) >= 5*time.Minute {
				hang = at.Add(time.Millisecond) // just after a look it answered
				return "http://127.0.0.1:5/#t=x", true
			}
			return "http://127.0.0.1:5/#t=x", hang.IsZero()
		},
		start:   func() (string, error) { return "", errors.New("the hung host holds the lock") },
		window:  w,
		notify:  func(attention.Notice) {},
		quitApp: func() {},
		hung:    func() (desk.Hung, bool) { return desk.Hung{PID: 7}, true },
		offer: func(on bool) {
			if on {
				offered = at
				// Done: the app quits at the next look.
				w.open = false
				if err := desk.MarkQuit(dir); err != nil {
					t.Error(err)
				}
			}
		},
	}
	l := &testLink{up: true, marks: make(chan struct{})}
	k.run(l, func() time.Time { return at }, func(d time.Duration) <-chan time.Time {
		if !hang.IsZero() && at.After(hang) {
			waitsSilent = append(waitsSilent, d)
		}
		at = at.Add(d)
		c := make(chan time.Time, 1)
		c <- at
		return c
	})
	if offered.IsZero() {
		t.Fatal("never offered")
	}
	if late := offered.Sub(hang); late > hungAfter+keepLook || late < hungAfter-keepLookLinked {
		t.Errorf("offered %s after the hang, want about %s", late, hungAfter)
	}
	for _, d := range waitsSilent {
		if d != keepLook {
			t.Fatalf("waited %s between looks the host did not answer, want %s", d, keepLook)
		}
	}
}
