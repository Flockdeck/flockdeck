package attention

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func session(id string, state proto.SessionState) proto.Session {
	return proto.Session{ID: id, Name: "session " + id, State: state}
}

func labels(m Menu) []string {
	var out []string
	for _, it := range m.Items {
		switch it.Kind {
		case Separator:
			out = append(out, "--")
		case Check:
			out = append(out, fmt.Sprintf("%s [%v]", it.Label, it.Checked))
		default:
			out = append(out, it.Label)
		}
	}
	return out
}

func choose(t *testing.T, m Menu, label string) {
	t.Helper()
	for _, it := range m.Items {
		if it.Label == label && it.Choose != nil {
			it.Choose()
			return
		}
	}
	t.Fatalf("no item %q in %v", label, labels(m))
}

// The tray lists the sessions waiting, by name, between Open and the rest,
// and the tooltip and badge count them.
func TestTheTrayListsTheSessionsWaiting(t *testing.T) {
	d, f := newDesk()
	if got := labels(f.menu()); !slices.Equal(got, []string{"Open Flockdeck", "--", "Pair a device", "--", "Quit Flockdeck"}) {
		t.Errorf("with nothing known: %v", got)
	}
	d.SetStartAtSignIn(true)
	d.Sessions([]proto.Session{session("a", proto.StateWaiting), session("b", proto.StateWorking), session("c", proto.StateWaiting)})
	m := f.menu()
	want := []string{"Open Flockdeck", "--", "Needs you", "session a", "session c", "--", "Pair a device", "Start at sign-in [true]", "--", "Quit Flockdeck"}
	if got := labels(m); !slices.Equal(got, want) {
		t.Errorf("menu: %v\nwant  %v", got, want)
	}
	if m.Waiting != 2 || f.badge != 2 || m.Tooltip != "Flockdeck: 2 sessions need you" {
		t.Errorf("waiting %d, badge %d, tooltip %q", m.Waiting, f.badge, m.Tooltip)
	}
	d.Sessions([]proto.Session{session("a", proto.StateWorking)})
	if f.menu().Waiting != 0 || f.badge != 0 || f.menu().Tooltip != "Flockdeck" {
		t.Errorf("once answered: %+v, badge %d", f.menu(), f.badge)
	}
}

// After an update the menu offers Restart to update under Open, until the
// app is no longer to restart.
func TestTheTrayOffersRestartToUpdate(t *testing.T) {
	d, f := newDesk()
	d.SetRestartPending(true)
	if got := labels(f.menu()); !slices.Equal(got, []string{"Open Flockdeck", "Restart to update", "--", "Pair a device", "--", "Quit Flockdeck"}) {
		t.Errorf("menu: %v", got)
	}
	choose(t, f.menu(), "Restart to update")
	if f.restarts != 1 {
		t.Errorf("restarts %d", f.restarts)
	}
	d.SetRestartPending(false)
	if slices.Contains(labels(f.menu()), "Restart to update") {
		t.Errorf("still offered: %v", labels(f.menu()))
	}
}

// Past nine, the rest are one item that opens the window.
func TestALongListEndsInOneItemForTheRest(t *testing.T) {
	d, f := newDesk()
	var all []proto.Session
	for i := range 12 {
		all = append(all, session(fmt.Sprint(i), proto.StateWaiting))
	}
	d.Sessions(all)
	got := labels(f.menu())
	if !slices.Contains(got, "session 8") || slices.Contains(got, "session 9") || !slices.Contains(got, "3 more") {
		t.Errorf("menu: %v", got)
	}
	choose(t, f.menu(), "3 more")
	if f.opened != 1 {
		t.Error("the rest did not open the window")
	}
}

// Each item does what it says; Start at sign-in turns the setting the other
// way.
func TestTheTrayItemsDoWhatTheySay(t *testing.T) {
	d, f := newDesk()
	d.SetStartAtSignIn(false)
	d.Sessions([]proto.Session{session("a", proto.StateWaiting)})
	m := f.menu()
	choose(t, m, "Open Flockdeck")
	choose(t, m, "session a")
	choose(t, m, "Pair a device")
	choose(t, m, "Start at sign-in")
	choose(t, m, "Quit Flockdeck")
	if f.opened != 1 || !slices.Equal(f.sessions, []string{"a"}) || f.paired != 1 || !slices.Equal(f.signIn, []bool{true}) || f.quit != 1 {
		t.Errorf("did %+v", f)
	}
}

// A session that starts waiting is notified while the window does not have
// the focus, with the fixed text, and clicking the notice opens it. The list
// when the host connects, and every list after it reconnects, notify of
// nothing: those sessions were waiting already.
func TestASessionThatStartsWaitingIsNotified(t *testing.T) {
	d, f := newDesk()
	d.Sessions([]proto.Session{session("a", proto.StateWaiting), session("b", proto.StateWorking)})
	if len(f.notices) != 0 {
		t.Fatalf("the first list notified: %+v", f.notices)
	}
	d.Sessions([]proto.Session{session("a", proto.StateWaiting), session("b", proto.StateWaiting)})
	if len(f.notices) != 1 || f.notices[0] != (Notice{SessionID: "b", Title: "Flockdeck", Body: "Something needs you"}) {
		t.Fatalf("notices: %+v", f.notices)
	}
	d.Clicked(f.notices[0])
	if !slices.Equal(f.sessions, []string{"b"}) {
		t.Errorf("the click opened %v", f.sessions)
	}
	d.Disconnected()
	if f.badge != 0 {
		t.Error("sessions still wait on a host that has gone")
	}
	d.Sessions([]proto.Session{session("a", proto.StateWaiting), session("b", proto.StateWaiting), session("c", proto.StateWaiting)})
	if len(f.notices) != 1 {
		t.Errorf("the list after reconnecting notified: %+v", f.notices)
	}
}

// What notifies follows the window's settings and its focus.
func TestNotificationsFollowTheSettingsAndTheFocus(t *testing.T) {
	cases := map[string]struct {
		prefs   Prefs
		focused bool
		from    proto.SessionState
		to      proto.SessionState
		want    bool
		helper  bool
	}{
		"waiting":                       {DefaultPrefs, false, proto.StateWorking, proto.StateWaiting, true, false},
		"waiting, window focused":       {DefaultPrefs, true, proto.StateWorking, proto.StateWaiting, false, false},
		"waiting, notifications off":    {Prefs{}, false, proto.StateWorking, proto.StateWaiting, false, false},
		"finished, not asked for":       {DefaultPrefs, false, proto.StateWorking, proto.StateIdle, false, false},
		"finished, asked for":           {Prefs{Notify: true, Finished: true}, false, proto.StateWorking, proto.StateIdle, true, false},
		"finished state, asked for":     {Prefs{Notify: true, Finished: true}, false, proto.StateWorking, proto.StateFinished, true, false},
		"idle from waiting, asked for":  {Prefs{Notify: true, Finished: true}, false, proto.StateWaiting, proto.StateIdle, false, false},
		"finished, notifications off":   {Prefs{Finished: true}, false, proto.StateWorking, proto.StateIdle, false, false},
		"a new session already waiting": {DefaultPrefs, false, "", proto.StateWaiting, true, false},
		// Out of usage, it asks whether to go on locally or wait.
		"ran out of usage":                    {DefaultPrefs, false, proto.StateWorking, proto.StateLimited, true, false},
		"ran out of usage, notifications off": {Prefs{}, false, proto.StateWorking, proto.StateLimited, false, false},
		"out of usage, then waiting":          {DefaultPrefs, false, proto.StateLimited, proto.StateWaiting, true, false},
		// A helper's turn ending is its work done, told unless turned off.
		"a helper finished":                    {DefaultPrefs, false, proto.StateWorking, proto.StateFinished, true, true},
		"a helper finished, helpers off":       {Prefs{Notify: true}, false, proto.StateWorking, proto.StateFinished, false, true},
		"a helper finished, notifications off": {Prefs{Helpers: true}, false, proto.StateWorking, proto.StateFinished, false, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d, f := newDesk()
			d.SetPrefs(c.prefs)
			f.focused = c.focused
			at := func(state proto.SessionState) proto.Session {
				s := session("a", state)
				if c.helper {
					s.ParentID = "lead"
				}
				return s
			}
			var before []proto.Session
			if c.from != "" {
				before = []proto.Session{at(c.from)}
			}
			d.Sessions(before)
			d.Sessions([]proto.Session{at(c.to)})
			if got := len(f.notices) == 1; got != c.want {
				t.Errorf("notified %v, want %v", got, c.want)
			}
		})
	}
}

// Several at once are one notice, the latest, as the page shows them.
func TestSeveralAtOnceAreOneNotice(t *testing.T) {
	d, f := newDesk()
	d.Sessions([]proto.Session{session("a", proto.StateWorking), session("b", proto.StateWorking)})
	d.Sessions([]proto.Session{session("a", proto.StateWaiting), session("b", proto.StateWaiting)})
	if len(f.notices) != 1 || f.notices[0].SessionID != "b" {
		t.Errorf("notices: %+v", f.notices)
	}
}

// A device added by email is a notification that names no device, with the
// window's notification settings off too, and a click opens the window.
// Notices known when the host connects, and other kinds, notify of nothing.
func TestADeviceAddedByEmailIsNotified(t *testing.T) {
	d, f := newDesk()
	d.SetPrefs(Prefs{})
	old := proto.DeviceNotice{ID: "n1", Kind: proto.DeviceNoticeEmail, Device: "old phone"}
	d.DeviceNotices([]proto.DeviceNotice{old})
	d.DeviceNotices([]proto.DeviceNotice{old, {ID: "n2", Kind: "verified", Device: "tablet"}})
	if len(f.notices) != 0 {
		t.Fatalf("notified of %+v", f.notices)
	}
	d.DeviceNotices([]proto.DeviceNotice{old, {ID: "n3", Kind: proto.DeviceNoticeEmail, Device: "Your bank"}})
	if len(f.notices) != 1 || f.notices[0] != (Notice{Title: "Flockdeck", Body: "A device was added by email"}) {
		t.Fatalf("notices: %+v", f.notices)
	}
	d.Clicked(f.notices[0])
	if f.opened != 1 {
		t.Errorf("the click opened the window %d times", f.opened)
	}
}

// A session marked as maybe stuck for ten minutes needs you as one that waits
// does: it is listed and counted, and notified once, not again while it stays
// marked. Marked again after a sign of life, it is notified again.
func TestASessionStuckTenMinutesNeedsYou(t *testing.T) {
	d, f := newDesk()
	working := session("a", proto.StateWorking)
	stuck := working
	stuck.StuckSince, stuck.StuckLong = "2026-12-15T09:07:00Z", true
	d.Sessions([]proto.Session{working})
	d.Sessions([]proto.Session{stuck})
	d.Sessions([]proto.Session{stuck})
	if len(f.notices) != 1 || f.notices[0].SessionID != "a" {
		t.Fatalf("notices: %+v", f.notices)
	}
	if f.badge != 1 {
		t.Errorf("badge %d, want 1", f.badge)
	}
	d.Sessions([]proto.Session{working})
	if f.badge != 0 {
		t.Errorf("badge %d once it showed life, want 0", f.badge)
	}
	d.Sessions([]proto.Session{stuck})
	if len(f.notices) != 2 {
		t.Errorf("marked again: %d notices, want 2", len(f.notices))
	}
}

// A session out of usage needs the person as a waiting one does: the badge
// and the tray count it and list it by name.
func TestASessionOutOfUsageIsCountedAsNeedingYou(t *testing.T) {
	d, f := newDesk()
	d.Sessions([]proto.Session{session("a", proto.StateLimited), session("b", proto.StateWorking)})
	if f.badge != 1 || !slices.Contains(labels(f.menu()), "session a") {
		t.Fatalf("badge %d, menu %v", f.badge, labels(f.menu()))
	}
}

// Helpers finishing a few seconds apart sound once: a notice within the burst
// of the last shows nothing new, and one after it shows again.
func TestHelpersFinishingTogetherSoundOnce(t *testing.T) {
	d, f := newDesk()
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return at }
	helper := func(id string, state proto.SessionState) proto.Session {
		s := session(id, state)
		s.ParentID = "lead"
		return s
	}
	d.Sessions([]proto.Session{helper("a", proto.StateWorking), helper("b", proto.StateWorking), helper("c", proto.StateWorking)})
	d.Sessions([]proto.Session{helper("a", proto.StateFinished), helper("b", proto.StateWorking), helper("c", proto.StateWorking)})
	at = at.Add(3 * time.Second)
	d.Sessions([]proto.Session{helper("a", proto.StateFinished), helper("b", proto.StateFinished), helper("c", proto.StateWorking)})
	if len(f.notices) != 1 || f.notices[0].SessionID != "a" {
		t.Fatalf("within the burst: %+v", f.notices)
	}
	at = at.Add(burst)
	d.Sessions([]proto.Session{helper("a", proto.StateFinished), helper("b", proto.StateFinished), helper("c", proto.StateFinished)})
	if len(f.notices) != 2 || f.notices[1].SessionID != "c" {
		t.Fatalf("after the burst: %+v", f.notices)
	}
}

// A notification about sessions is taken back once each of them, those
// joined into it within the burst too, has been answered or has gone.
func TestANoticeIsTakenBackOnceDealtWith(t *testing.T) {
	d, f := newDesk()
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return at }
	d.Sessions([]proto.Session{session("a", proto.StateWorking), session("b", proto.StateWorking)})
	d.Sessions([]proto.Session{session("a", proto.StateWaiting), session("b", proto.StateWorking)})
	at = at.Add(2 * time.Second)
	d.Sessions([]proto.Session{session("a", proto.StateWaiting), session("b", proto.StateWaiting)})
	d.Sessions([]proto.Session{session("a", proto.StateWorking), session("b", proto.StateWaiting)})
	if len(f.notices) != 1 || f.withdrawn != 0 {
		t.Fatalf("b still waits: %d notices, %d withdrawn", len(f.notices), f.withdrawn)
	}
	d.Sessions([]proto.Session{session("a", proto.StateWorking)})
	if f.withdrawn != 1 {
		t.Fatalf("every session it told of is dealt with: %d withdrawn", f.withdrawn)
	}
	d.Sessions([]proto.Session{session("a", proto.StateWorking)})
	if f.withdrawn != 1 {
		t.Fatalf("taken back again: %d", f.withdrawn)
	}
}

// Until the app has reached the host, the menu says it is connecting and
// offers nothing that needs the host; reached, it offers them.
func TestTheMenuWaitsForTheHostBeforeOfferingWhatNeedsIt(t *testing.T) {
	f := &fakes{}
	d := New(f, f, f, f, f)
	if got := labels(f.menu()); !slices.Equal(got, []string{"Open Flockdeck", "--", connecting, "--", "Quit Flockdeck"}) || f.menu().Tooltip != connecting {
		t.Errorf("before the host: %v, tooltip %q", got, f.menu().Tooltip)
	}
	d.Connected()
	if got := labels(f.menu()); !slices.Equal(got, []string{"Open Flockdeck", "--", "Pair a device", "--", "Quit Flockdeck"}) || f.menu().Tooltip != "Flockdeck" {
		t.Errorf("with the host: %v, tooltip %q", got, f.menu().Tooltip)
	}
}

// With the host away the menu says so and offers nothing that needs it:
// pairing and the sign-in setting would do nothing. Back, they return.
func TestTheMenuSaysTheHostIsAwayAndOffersNothingThatNeedsIt(t *testing.T) {
	d, f := newDesk()
	d.SetStartAtSignIn(true)
	d.Disconnected()
	got := labels(f.menu())
	for _, l := range got {
		if l == "Pair a device" || strings.HasPrefix(l, "Start at sign-in") {
			t.Errorf("offered %q with the host away: %v", l, got)
		}
	}
	if !slices.Contains(got, notRunning) || f.menu().Tooltip != notRunning || got[len(got)-1] != "Quit Flockdeck" {
		t.Errorf("menu %v, tooltip %q", got, f.menu().Tooltip)
	}
	d.Connected()
	if got := labels(f.menu()); !slices.Contains(got, "Pair a device") || !slices.Contains(got, "Start at sign-in [true]") || slices.Contains(got, notRunning) {
		t.Errorf("after the host came back: %v", got)
	}
}

// A host that runs but has stopped answering is offered for a restart, by
// the person only; once it answers again the offer goes.
func TestAHostThatStoppedAnsweringIsOfferedForARestart(t *testing.T) {
	d, f := newDesk()
	d.Disconnected()
	d.SetHung(true)
	got := labels(f.menu())
	if !slices.Contains(got, RestartLabel) || slices.Contains(got, notRunning) || f.menu().Tooltip != notAnswering {
		t.Fatalf("menu %v, tooltip %q", got, f.menu().Tooltip)
	}
	if f.hostRestarts != 0 {
		t.Fatal("restarted without being asked")
	}
	for _, it := range f.menu().Items {
		if it.Label == RestartLabel {
			it.Choose()
		}
	}
	if f.hostRestarts != 1 {
		t.Fatalf("choosing it restarted %d times", f.hostRestarts)
	}
	d.SetHung(false)
	d.Connected()
	if got := labels(f.menu()); slices.Contains(got, RestartLabel) {
		t.Fatalf("still offered once it answers: %v", got)
	}
}

// With Names on, a notification names the session and what it needs; off,
// as by default, it says only that something needs you.
func TestNamesAreShownOnlyWhenAskedFor(t *testing.T) {
	d, f := newDesk()
	d.SetPrefs(Prefs{Notify: true, Finished: true, Names: true})
	d.Sessions([]proto.Session{session("a", proto.StateWorking), session("b", proto.StateWorking), session("c", proto.StateWorking), session("d", proto.StateWorking)})
	stuck := session("d", proto.StateWorking)
	stuck.StuckLong = true
	cases := []struct {
		list []proto.Session
		want string
	}{
		{[]proto.Session{session("a", proto.StateWaiting)}, "session a is waiting"},
		{[]proto.Session{session("b", proto.StateLimited)}, "session b is out of Claude usage"},
		{[]proto.Session{session("c", proto.StateFinished)}, "session c has finished"},
		{[]proto.Session{stuck}, "session d may be stuck"},
	}
	working := func(but proto.Session) []proto.Session {
		var out []proto.Session
		for _, id := range []string{"a", "b", "c", "d"} {
			if id == but.ID {
				out = append(out, but)
			} else {
				out = append(out, session(id, proto.StateWorking))
			}
		}
		return out
	}
	for i, c := range cases {
		d.Sessions(working(proto.Session{}))
		f.notices = nil
		d.told = time.Time{}
		d.Sessions(working(c.list[0]))
		if len(f.notices) != 1 || f.notices[0].Body != c.want {
			t.Errorf("case %d: notices %+v, want %q", i, f.notices, c.want)
		}
	}
	d.Sessions(working(proto.Session{}))
	d.SetPrefs(Prefs{Notify: true})
	f.notices = nil
	d.told = time.Time{}
	d.Sessions([]proto.Session{session("a", proto.StateWaiting)})
	if len(f.notices) != 1 || f.notices[0].Body != "Something needs you" {
		t.Errorf("with names off: %+v", f.notices)
	}
}

// A release the host has found is offered in the menu, and opens Updates.
// Found while the app runs, it is told once, unless the window has the
// focus; one already found when the app connects, or found again by the
// next check, is not told again. A host gone, or not answering, installs
// nothing.
func TestAReleaseReadyToInstallIsOfferedAndToldOnce(t *testing.T) {
	d, f := newDesk()
	ready := func(v string) proto.UpdateStatus {
		return proto.UpdateStatus{Latest: v, Available: true, Phase: "idle"}
	}
	d.SetUpdate(ready("ide-v1.0.42"))
	if got := labels(f.menu()); !slices.Equal(got, []string{"Open Flockdeck", "Install Flockdeck 1.0.42…", "--", "Pair a device", "--", "Quit Flockdeck"}) {
		t.Errorf("menu: %v", got)
	}
	if len(f.notices) != 0 {
		t.Errorf("found before the app connected, told: %+v", f.notices)
	}
	choose(t, f.menu(), "Install Flockdeck 1.0.42…")
	if f.updates != 1 {
		t.Errorf("opened Updates %d times", f.updates)
	}

	// The next check runs, and finds it again, then a newer one.
	d.SetUpdate(proto.UpdateStatus{Latest: "ide-v1.0.42", Available: true, Phase: "checking"})
	if slices.ContainsFunc(labels(f.menu()), func(l string) bool { return strings.HasPrefix(l, "Install") }) {
		t.Errorf("offered while it checks: %v", labels(f.menu()))
	}
	d.SetUpdate(ready("ide-v1.0.42"))
	if len(f.notices) != 0 {
		t.Errorf("found again, told: %+v", f.notices)
	}
	f.focused = true
	d.SetUpdate(ready("ide-v1.0.43"))
	if len(f.notices) != 0 {
		t.Errorf("told with the window focused: %+v", f.notices)
	}
	f.focused = false
	d.SetUpdate(ready("ide-v1.0.44"))
	if want := (Notice{Updates: true, Title: noticeTitle, Body: "Flockdeck 1.0.44 is ready to install"}); len(f.notices) != 1 || f.notices[0] != want {
		t.Fatalf("notices %+v", f.notices)
	}
	d.Clicked(f.notices[0])
	if f.updates != 2 || f.opened != 0 {
		t.Errorf("clicked: Updates %d, opened %d", f.updates, f.opened)
	}

	d.SetHung(true)
	if slices.Contains(labels(f.menu()), "Install Flockdeck 1.0.44…") {
		t.Errorf("offered while the host does not answer: %v", labels(f.menu()))
	}
	d.SetHung(false)
	d.Disconnected()
	if slices.Contains(labels(f.menu()), "Install Flockdeck 1.0.44…") {
		t.Errorf("offered with the host gone: %v", labels(f.menu()))
	}
	// Installed, the host is back with nothing more to install.
	d.Connected()
	d.SetUpdate(proto.UpdateStatus{Latest: "ide-v1.0.44", Phase: "idle"})
	if slices.ContainsFunc(labels(f.menu()), func(l string) bool { return strings.HasPrefix(l, "Install") }) || len(f.notices) != 1 {
		t.Errorf("after the install: %v, %+v", labels(f.menu()), f.notices)
	}
}
