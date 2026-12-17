// Package attention decides what the desktop app shows outside its window:
// the tray icon and its menu, the taskbar or dock badge, and the system's
// notifications, from the host's sessions. It holds no GUI code: the app gives
// it a Tray, a Badge, a Notifier and a Window, and its Actions.
package attention

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/whatsnew"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Tray shows the icon in the notification area or menu bar, and its menu.
type Tray interface {
	Show(Menu)
}

// Badge shows the number of sessions waiting on the taskbar button or dock
// icon. Zero takes it away.
type Badge interface {
	SetCount(n int)
}

// Notifier shows a system notification. Clicking it is reported to
// Desk.Clicked. Withdraw takes the one shown back, where the system can.
type Notifier interface {
	Notify(Notice)
	Withdraw()
}

// Window is the app's window, as far as notifications care.
type Window interface {
	// Focused reports whether the window is open and has the focus: the
	// window then shows what changed itself.
	Focused() bool
}

// Actions are what the tray menu and notifications do.
type Actions interface {
	Open()
	OpenSession(id string)
	Pair()
	SetStartAtSignIn(on bool)
	// RestartToUpdate restarts the app into the version an update put in
	// place.
	RestartToUpdate()
	// RestartHost asks the person, saying what is running, then ends the
	// host that stopped answering and starts it again.
	RestartHost()
	// OpenUpdates opens the window's Updates, where a release is installed.
	OpenUpdates()
	Quit()
}

// Prefs are what the window's Notifications settings say of system
// notifications. The window sends them when they change, and the app keeps
// them for when it runs with no window.
type Prefs struct {
	// Notify shows a notification when a session waits.
	Notify bool `json:"notify"`
	// Finished shows one when a session finishes its turn as well.
	Finished bool `json:"finished"`
	// Helpers shows one when a helper finishes, whatever Finished says: a
	// helper's turn ending is its work done.
	Helpers bool `json:"helpers"`
	// Names has a notification name the session and what it needs, such as
	// "Docs is waiting", in place of the fixed text. Off by default: a
	// notification can show on a locked screen.
	Names bool `json:"names"`
}

// DefaultPrefs apply until the window has sent its own.
var DefaultPrefs = Prefs{Notify: true, Helpers: true}

// Notice is a system notification. It can show on a locked screen, so, as the
// browser's does, it names no project, command or session.
type Notice struct {
	SessionID string
	// Updates says it is about a release ready to install: clicked, it
	// opens Updates.
	Updates bool
	Title   string
	Body    string
}

// The notices' fixed text, as the page's own notifications have it.
const (
	noticeTitle = "Flockdeck"
	waitingBody = "Something needs you"
	// emailBody names no device: whoever paired chose its name, and the
	// notice can show on a locked screen.
	emailBody = "A device was added by email"
)

// Sample is the notice Send test shows: the text a real one has, about no
// session.
var Sample = Notice{Title: noticeTitle, Body: waitingBody}

// Menu is the tray's tooltip, its mark, and its items.
type Menu struct {
	Tooltip string
	// Waiting is how many sessions wait: the icon has its waiting mark, and
	// the macOS menu bar shows the number beside it.
	Waiting int
	Items   []Item
}

// ItemKind is what a menu item is.
type ItemKind int

// Kinds of menu item.
const (
	Action ItemKind = iota
	Check
	Separator
	// Heading is a label that does nothing when chosen.
	Heading
)

// Item is one entry in the tray menu.
type Item struct {
	Kind    ItemKind
	Label   string
	Checked bool
	// Choose does what the item says. Nil for separators and headings.
	Choose func()
}

// shownWaiting is how many waiting sessions the menu lists by name; the rest
// are one item that opens the window.
const shownWaiting = 9

// burst is how close together sessions' notices are one: the system shows a
// replaced notice afresh, with its sound, so helpers finishing a few seconds
// apart would each sound. The tray and badge still count every one. The
// page's own notifications wait as long (burstMs in notify/burst.ts).
const burst = 8 * time.Second

// Desk turns the host's sessions into what the tray, badge and notifications
// show. Its methods may be called from any goroutine, the GUI's own among
// them: they hold its state's lock only to read or change the state, never
// while a port runs, as a port may wait on that thread.
type Desk struct {
	tray     Tray
	badge    Badge
	notifier Notifier
	window   Window
	actions  Actions

	// drawing keeps one redraw at a time, each from the state as it is then.
	drawing sync.Mutex

	mu sync.Mutex
	// states is each session's last state, nil until the first list since
	// the host connected: that list notifies of nothing.
	states map[string]proto.SessionState
	// stuck is the sessions marked as maybe stuck for ten minutes, which need
	// the person as one that waits does.
	stuck   map[string]bool
	waiting []proto.Session
	prefs   Prefs
	// startAtSignIn is nil until the host has said.
	startAtSignIn *bool
	// restart says the app is to restart into an update's version.
	restart bool
	// reached says the app has had the host since it started, and down
	// that the host went away and has not come back. Until it is reached,
	// and while it is down, what needs it is not offered, and the menu
	// says why.
	reached bool
	down    bool
	// hung says the host holds on but has stopped answering: the menu
	// offers to restart it.
	hung bool
	// update is the release the host has found ready to install, by name,
	// "" for none; updateKnown says the host has told it since it
	// connected: what it says first notifies of nothing. updateSeen is the
	// last release told of or known, so that one is told of once, though
	// a check hides it while it runs.
	update      string
	updateKnown bool
	updateSeen  string
	// notices are the device notices already known, nil until the first
	// list since the host connected: that list notifies of nothing.
	notices map[string]bool
	// now is the clock, replaced by tests; told is when a session's notice
	// last showed.
	now  func() time.Time
	told time.Time
	// standsFor is the sessions the notification out now is about, as they
	// were when told: once each has moved on, it says nothing true.
	standsFor map[string]toldAs
}

// toldAs is a session as a notification told of it.
type toldAs struct {
	state proto.SessionState
	stuck bool
}

// New returns a Desk with the default prefs and no sessions, and shows its
// tray.
func New(tray Tray, badge Badge, notifier Notifier, window Window, actions Actions) *Desk {
	d := &Desk{tray: tray, badge: badge, notifier: notifier, window: window, actions: actions, prefs: DefaultPrefs, now: time.Now}
	d.redraw()
	return d
}

// Sessions is told every session the host has, each time one changes.
func (d *Desk) Sessions(all []proto.Session) {
	d.mu.Lock()
	first := d.states == nil
	old, oldStuck := d.states, d.stuck
	d.states = make(map[string]proto.SessionState, len(all))
	d.stuck = map[string]bool{}
	d.waiting = d.waiting[:0]
	var notices []Notice
	for _, s := range all {
		d.states[s.ID] = s.State
		if s.StuckLong {
			d.stuck[s.ID] = true
		}
		if needsYou(s) {
			d.waiting = append(d.waiting, s)
		}
		if !first && d.notable(old[s.ID], oldStuck[s.ID], s) {
			notices = append(notices, Notice{SessionID: s.ID, Title: noticeTitle, Body: d.bodyLocked(s)})
		}
	}
	now := d.now()
	soon := now.Sub(d.told) < burst
	withdraw := d.dealtWithLocked(all)
	d.mu.Unlock()
	d.redraw()
	if withdraw {
		d.notifier.Withdraw()
	}
	if len(notices) == 0 || d.window.Focused() {
		return
	}
	d.mu.Lock()
	if soon {
		// Joined into the notification out, if there is one.
		if len(d.standsFor) > 0 {
			d.tellLocked(all, notices)
		}
		d.mu.Unlock()
		return
	}
	d.told = now
	d.standsFor = map[string]toldAs{}
	d.tellLocked(all, notices)
	d.mu.Unlock()
	// One at a time, as the page shows them: the latest stands for the rest.
	d.notifier.Notify(notices[len(notices)-1])
}

// tellLocked has the notification out stand for the sessions of notices too.
func (d *Desk) tellLocked(all []proto.Session, notices []Notice) {
	for _, n := range notices {
		for _, s := range all {
			if s.ID == n.SessionID {
				d.standsFor[s.ID] = toldAs{s.State, s.StuckLong}
			}
		}
	}
}

// dealtWithLocked forgets the sessions the notification out stands for that
// have moved on or gone, and reports whether that left none.
func (d *Desk) dealtWithLocked(all []proto.Session) bool {
	if len(d.standsFor) == 0 {
		return false
	}
	for id, was := range d.standsFor {
		i := slices.IndexFunc(all, func(s proto.Session) bool { return s.ID == id })
		if i < 0 || all[i].State != was.state || was.stuck && !all[i].StuckLong {
			delete(d.standsFor, id)
		}
	}
	return len(d.standsFor) == 0
}

// DeviceNotices is told the host's device notices each time they change. A
// device added by email is shown as a notification whatever the Prefs say,
// so that the person hears of it at once and can remove it in the window.
func (d *Desk) DeviceNotices(all []proto.DeviceNotice) {
	d.mu.Lock()
	first := d.notices == nil
	added := false
	known := make(map[string]bool, len(all))
	for _, n := range all {
		known[n.ID] = true
		added = added || !first && !d.notices[n.ID] && n.Kind == proto.DeviceNoticeEmail
	}
	d.notices = known
	if added && !d.window.Focused() {
		// It replaces any notice about sessions, which is then not to be taken back.
		d.standsFor = nil
	}
	d.mu.Unlock()
	if added && !d.window.Focused() {
		d.notifier.Notify(Notice{Title: noticeTitle, Body: emailBody})
	}
}

// bodyLocked is what a notification of s says: the fixed text, or with
// Names on, the session's name and what it needs, never what it was asked
// or what it wrote.
func (d *Desk) bodyLocked(s proto.Session) string {
	switch {
	case !d.prefs.Names:
		return waitingBody
	case s.StuckLong:
		return s.Name + " may be stuck"
	case s.State == proto.StateWaiting:
		return s.Name + " is waiting"
	case s.State == proto.StateLimited:
		return s.Name + " is out of Claude usage"
	}
	return s.Name + " has finished"
}

// needsYou is whether a session waits for the person: one that waits, one
// that ran out of Claude usage and asks whether to go on locally or wait, and
// one marked as maybe stuck for ten minutes, which only they can end.
func needsYou(s proto.Session) bool {
	return s.State == proto.StateWaiting || s.State == proto.StateLimited || s.StuckLong
}

// notable reports whether a change of state is one to notify of: a session
// that starts waiting or runs out of usage, or has been marked as maybe stuck
// for ten minutes, or,
// when asked for, one that finishes its turn, which for a helper is asked for
// unless turned off.
func (d *Desk) notable(was proto.SessionState, wasStuck bool, s proto.Session) bool {
	is := s.State
	switch {
	case !d.prefs.Notify:
		return false
	case s.StuckLong:
		return !wasStuck
	case is == proto.StateWaiting || is == proto.StateLimited:
		return was != is
	case was == proto.StateWorking && (is == proto.StateIdle || is == proto.StateFinished):
		return d.prefs.Finished || d.prefs.Helpers && s.ParentID != ""
	}
	return false
}

// Disconnected is told that the host has gone. Nothing waits on a host that
// is not there, and the list that comes when it is back notifies of nothing.
func (d *Desk) Disconnected() {
	d.mu.Lock()
	d.states, d.stuck = nil, nil
	d.notices = nil
	d.waiting = nil
	d.update, d.updateKnown = "", false
	d.down = true
	d.mu.Unlock()
	d.redraw()
}

// Connected is told the app has the host again.
func (d *Desk) Connected() {
	d.mu.Lock()
	was := d.down || !d.reached
	d.down, d.reached = false, true
	d.mu.Unlock()
	if was {
		d.redraw()
	}
}

// SetHung is told whether the host has stopped answering while it still
// runs, which only the person may have ended.
func (d *Desk) SetHung(on bool) {
	d.mu.Lock()
	same := d.hung == on
	d.hung = on
	d.mu.Unlock()
	if !same {
		d.redraw()
	}
}

// connecting is the menu's line, and the tooltip, until the app has reached
// the host; notRunning while the host is away; notAnswering while it runs
// but has stopped answering.
const (
	connecting   = "Connecting to Flockdeck"
	notRunning   = "Flockdeck is not running: starting it again"
	notAnswering = "Flockdeck is not answering"
	// RestartLabel is the menu item that restarts a host that is not
	// answering.
	RestartLabel = "Restart Flockdeck…"
)

// SetPrefs applies the window's Notifications settings.
func (d *Desk) SetPrefs(p Prefs) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prefs = p
}

// SetStartAtSignIn is told whether the host starts at sign-in.
func (d *Desk) SetStartAtSignIn(on bool) {
	d.mu.Lock()
	same := d.startAtSignIn != nil && *d.startAtSignIn == on
	d.startAtSignIn = &on
	d.mu.Unlock()
	if !same {
		d.redraw()
	}
}

// SetRestartPending is told whether the app is to restart into the version an
// update put in place: the menu then offers Restart to update.
func (d *Desk) SetRestartPending(on bool) {
	d.mu.Lock()
	same := d.restart == on
	d.restart = on
	d.mu.Unlock()
	if !same {
		d.redraw()
	}
}

// SetUpdate is told the host's update status: when it has found a release to
// install, the menu offers it, and finding one while the app runs shows a
// notification, as the window does, unless the window has the focus.
func (d *Desk) SetUpdate(u proto.UpdateStatus) {
	v := ""
	if u.Available && u.Latest != "" && u.Phase == "idle" {
		v = cmp.Or(whatsnew.Named(u.Latest), u.Latest)
	}
	d.mu.Lock()
	same := d.update == v
	tell := v != "" && v != d.updateSeen && d.updateKnown
	d.update, d.updateKnown = v, true
	if v != "" {
		d.updateSeen = v
	}
	d.mu.Unlock()
	if same {
		return
	}
	d.redraw()
	if tell && !d.window.Focused() {
		d.mu.Lock()
		// It replaces any notice about sessions, which is then not to be taken back.
		d.standsFor = nil
		d.mu.Unlock()
		d.notifier.Notify(Notice{Updates: true, Title: noticeTitle, Body: updateBody(v)})
	}
}

// updateBody is what tells of release v, as the window's notice does.
func updateBody(v string) string { return "Flockdeck " + v + " is ready to install" }

// Clicked is told that a notification was clicked: it opens the session it
// was about, or Updates.
func (d *Desk) Clicked(n Notice) {
	if n.Updates {
		d.actions.OpenUpdates()
		return
	}
	if n.SessionID == "" {
		d.actions.Open()
		return
	}
	d.actions.OpenSession(n.SessionID)
}

// redraw draws the tray and badge as they are now.
func (d *Desk) redraw() {
	d.drawing.Lock()
	defer d.drawing.Unlock()
	d.mu.Lock()
	n := len(d.waiting)
	m := Menu{Tooltip: tooltip(n), Waiting: n, Items: d.items()}
	if why := d.awayLocked(); why != "" {
		m.Tooltip = why
	}
	d.mu.Unlock()
	d.badge.SetCount(n)
	d.tray.Show(m)
}

func tooltip(waiting int) string {
	switch waiting {
	case 0:
		return "Flockdeck"
	case 1:
		return "Flockdeck: a session needs you"
	}
	return fmt.Sprintf("Flockdeck: %d sessions need you", waiting)
}

// items are the menu's. d.mu is held.
func (d *Desk) items() []Item {
	a := d.actions
	items := []Item{{Kind: Action, Label: "Open Flockdeck", Choose: a.Open}}
	if d.restart {
		items = append(items, Item{Kind: Action, Label: "Restart to update", Choose: a.RestartToUpdate})
	}
	// A host that stopped answering installs nothing.
	if d.update != "" && !d.hung {
		items = append(items, Item{Kind: Action, Label: "Install Flockdeck " + d.update + "…", Choose: a.OpenUpdates})
	}
	if len(d.waiting) > 0 {
		items = append(items, Item{Kind: Separator}, Item{Kind: Heading, Label: "Needs you"})
		for i, s := range d.waiting {
			if i == shownWaiting {
				items = append(items, Item{Kind: Action, Label: fmt.Sprintf("%d more", len(d.waiting)-shownWaiting), Choose: a.Open})
				break
			}
			id := s.ID
			items = append(items, Item{Kind: Action, Label: sessionLabel(s), Choose: func() { a.OpenSession(id) }})
		}
	}
	if why := d.awayLocked(); why != "" {
		// Pairing and the sign-in setting are the host's: chosen now, they
		// would do nothing.
		items = append(items, Item{Kind: Separator}, Item{Kind: Heading, Label: why})
		if d.hung {
			items = append(items, Item{Kind: Action, Label: RestartLabel, Choose: a.RestartHost})
		}
		return append(items, Item{Kind: Separator}, Item{Kind: Action, Label: "Quit Flockdeck", Choose: a.Quit})
	}
	items = append(items, Item{Kind: Separator}, Item{Kind: Action, Label: "Pair a device", Choose: a.Pair})
	if d.startAtSignIn != nil {
		on := *d.startAtSignIn
		items = append(items, Item{Kind: Check, Label: "Start at sign-in", Checked: on, Choose: func() { a.SetStartAtSignIn(!on) }})
	}
	return append(items, Item{Kind: Separator}, Item{Kind: Action, Label: "Quit Flockdeck", Choose: a.Quit})
}

// awayLocked is why the host cannot be asked anything now, "" when it can.
// d.mu is held.
func (d *Desk) awayLocked() string {
	switch {
	case d.hung:
		return notAnswering
	case d.down:
		return notRunning
	case !d.reached:
		return connecting
	}
	return ""
}

// sessionLabel is how the menu names a waiting session.
func sessionLabel(s proto.Session) string {
	if s.Name == "" {
		return "A session"
	}
	return s.Name
}
