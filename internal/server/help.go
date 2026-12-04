package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/agent"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/keybindings"
	"github.com/jmwri/flockdeck/internal/keytable"
	"github.com/jmwri/flockdeck/internal/store"
)

// The help pages are prose and are fetched over HTTP the first time they are
// asked for, because they are large, static and wanted rarely. The key table
// and the preferences are neither: the palette needs the table before the
// first keystroke, so both ride the control socket and arrive with the state.

// helloMsg is the first thing a window is sent. It carries what the interface
// needs before it can draw anything: the actions it offers, and what this
// person has already been shown.
type helloMsg struct {
	Type  string      `json:"type"`
	Keys  []keyView   `json:"keys"`
	Prefs store.Prefs `json:"prefs"`
	// KeyOverrides and KeysHidden are the key table again, for a window that
	// reads the defaults from keys.json under /assets/ (cap keyOverrides):
	// the id and binding of every action this person has remapped, and the ids
	// a window reached through the relay is not offered. Keys above carries the
	// same table whole and stays for one release for windows without the cap.
	KeyOverrides map[string]string `json:"keyOverrides,omitempty"`
	KeysHidden   []string          `json:"keysHidden,omitempty"`
	// Remote says the window was reached through the relay, so that it can
	// leave out what only the desk may do: restart onto an update, turn
	// remote access off or on, set an API key. The snapshot cannot say it,
	// being one message broadcast to every window alike.
	Remote bool `json:"remote,omitempty"`
	// RadarUnavailable is why the conflict radar cannot be turned on on this
	// machine -- git is missing, or older than merge-tree needs -- or empty
	// when it can. Settings says it beside the switch.
	RadarUnavailable string `json:"radarUnavailable,omitempty"`
	// RadarChecking says the version of git has not been read yet. The switch is
	// shown as checking until radarSupportMsg says what it found.
	RadarChecking bool `json:"radarChecking,omitempty"`
	// E2EPublicKey is this machine's own end-to-end public key (internal/e2e),
	// base64url, given only to a window reached through the relay: the "host"
	// side of the StartDeviceHandshake it runs for each terminal socket it
	// opens here. Left out for a local window, which needs nothing to
	// encrypt against itself, and for a remote one before this machine has
	// made an identity of its own yet.
	E2EPublicKey string `json:"e2ePublicKey,omitempty"`
	// Artifacts says the artifacts socket can be used by this window's device:
	// at least one kind is switched on for it. Left out otherwise, which is
	// what hides the tab. Sent only to a window reached through the relay.
	Artifacts *artifactsCap `json:"artifacts,omitempty"`
	// Role is "viewer" for a device the desk limited to viewing (store.RoleViewer),
	// and WatchPanes whether it may also watch panes. Both are left out for a
	// full device and for a window on this machine.
	Role       string `json:"role,omitempty"`
	WatchPanes bool   `json:"watchPanes,omitempty"`
	// CanApprove says the desk let this window's device answer a structured
	// pane's permission requests from its phone (since API 1.26, cap
	// deviceApprove), so the phone app knows whether to open the approvals
	// socket. It is the switch only: the socket still checks the device's key.
	// Sent only to a window reached through the relay, and only when true.
	CanApprove bool `json:"canApprove,omitempty"`
	// API is the version of this socket's API and the features it has (apiversion.go).
	API *apiInfo `json:"api"`
}

// radarSupport and radarWatch are gitx's answers about merge-tree, as variables
// for the tests that connect a window before git has been asked and that make a
// failed probe mend.
var (
	radarSupport = gitx.MergeTreeSupport
	radarWatch   = gitx.WatchMergeTreeSupport
)

// radarSupportMsg tells every window what the version of git came to, for the
// ones that were sent a hello before it was read, and again whenever the answer
// changes.
type radarSupportMsg struct {
	Type        string `json:"type"`
	Unavailable string `json:"unavailable,omitempty"`
}

// announceRadarSupport tells every window each answer about the version of git,
// as it changes, until one is final or the server closes. A probe that failed
// is asked again after a minute (gitx.MergeTreeSupport), and may come out
// differently; a hello built later reads the current answer, and a window
// already open is sent this. It is sent whether or not the radar can run, so
// that a switch shown as checking is settled either way.
func (s *Server) announceRadarSupport() {
	var since uint64
	for {
		ok, why, gen, final, known := radarWatch(since, s.closed)
		if !known {
			return
		}
		since = gen
		msg := radarSupportMsg{Type: "radarSupport"}
		if !ok {
			msg.Unavailable = why
		}
		if data, err := json.Marshal(msg); err == nil {
			s.do(func() {
				for _, cl := range s.clientList() {
					cl.send(data)
				}
			})
		}
		if final {
			return
		}
	}
}

// keyView is one action as a window is told of it: help.Key, with whether
// keybindings.json gives it something other than its built-in binding.
// Settings › Keybindings is the only reader of Overridden -- it is what
// lights up a row's Reset and the section's "Reset every shortcut" -- but it
// rides on every hello and every keyTableMsg alike, the same as every other
// field here, rather than being asked for on its own.
type keyView struct {
	keytable.Key
	Overridden bool `json:"overridden,omitempty"`
}

// sendHello gives a freshly connected window the key table and the prefs. It
// runs on the workspace goroutine, which is what owns s.prefs.
func (s *Server) sendHello(c *controlClient) {
	msg := helloMsg{Type: "hello", Keys: s.effectiveKeys(c.limited()), Prefs: prefsFor(c, s.prefs), Remote: c.remote, API: apiFor(c.remote)}
	msg.KeyOverrides, msg.KeysHidden = s.keyDeltas(c.limited())
	// A viewer is told what it is, so its window can say so, and is sent none of
	// the desk's preferences.
	if a := s.accessOf(c); a.EffectiveRole() != store.RoleFull {
		msg.Prefs = store.Prefs{}
		msg.Role, msg.WatchPanes = string(a.EffectiveRole()), a.WatchPanes
	}
	// Asked without waiting: the version of git is read in the background. Until
	// it has been, the window is told it is being checked, and is sent the answer
	// when there is one (announceRadarSupport).
	if ok, why, known := radarSupport(); !known {
		msg.RadarChecking = true
	} else if !ok {
		msg.RadarUnavailable = why
	}
	if c.remote {
		if ra := s.remoteAccess(); ra != nil {
			msg.E2EPublicKey = ra.E2EPublicKey()
		}
		if c.deskOrigin && msg.E2EPublicKey != "" {
			if _, ok := s.remoteAccess().(channelResponder); ok {
				msg.API.Caps = append(msg.API.Caps, capControlE2E)
			}
		}
		// This is the switch, not the gate. A control window reached through the
		// relay has no key the handshake proved (that is the sealed sockets'), and
		// asking the relay for one would make hello wait on the network, so the key
		// is not checked here. It only tells the phone whether to open the approvals
		// socket; the socket's own gate is mayApproveWithKey with the key it proved.
		// The roster refresh clears a grant whose key changed (reconcileApprovals),
		// so this goes false soon after.
		msg.CanApprove = s.approveSwitchOn(c.device)
		if artifactsOffered(s.prefs.RemoteArtifacts, c.device) {
			msg.Artifacts = &artifactsCap{V: 1}
			c.artifactsTold.Store(artifactsTellYes)
		} else {
			c.artifactsTold.Store(artifactsTellNo)
		}
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	c.send(data)
}

// effectiveKeys is the key table a window is sent: the table the server was given (Config.Keys) with every
// remapping in keybindings.json applied, and -- for a window reached through
// the relay -- without what only the desk may do.
//
// The overrides are read fresh each call, the way agents.json is: a remap
// saved from one window has to reach every other window's palette and
// keydown handling, and it does, through keyTableMsg, but a window connecting
// for the first time has no earlier keyTableMsg to have caught.
func (s *Server) effectiveKeys(remote bool) []keyView {
	overrides := loadOverrides()
	eff := keybindings.Effective(s.keys, overrides)
	views := make([]keyView, len(eff))
	for i, k := range eff {
		_, overridden := overrides[k.ID]
		views[i] = keyView{Key: k, Overridden: overridden}
	}
	if !remote {
		return views
	}
	return remoteFiltered(views)
}

// readOverrides is keybindings.json's remappings. A read that fails is tried
// again a couple of times: a virus scanner or a second window's write can hold
// the file for a moment, and a failed read taken as "no remappings" would send
// a window the built-in bindings while the user's own are still on disk.
func readOverrides() (map[string]string, error) {
	var err error
	for try := 0; try < 3; try++ {
		var f *keybindings.File
		if f, err = keybindings.Load(); err == nil {
			return f.Overrides, nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	return nil, err
}

// loadOverrides is keybindings.json's remappings, or none when it cannot be read.
func loadOverrides() map[string]string {
	m, _ := readOverrides()
	return m
}

// keyDeltas is what a window needs, together with keys.json, to have the table
// effectiveKeys sends: the remappings of the actions the table has, and the ids
// a window reached through the relay is not offered.
func (s *Server) keyDeltas(remote bool) (map[string]string, []string) {
	var overrides map[string]string
	for id, keys := range loadOverrides() {
		if _, ok := s.keys.Lookup(id); !ok || (remote && hiddenFromRemote(id)) {
			continue
		}
		if overrides == nil {
			overrides = map[string]string{}
		}
		overrides[id] = keys
	}
	if !remote {
		return overrides, nil
	}
	return overrides, slices.Clone(remoteHidden)
}

// remoteHidden are the actions only the desk may do (see remoteFiltered).
var remoteHidden = []string{"detach", "quit", "helpers"}

func hiddenFromRemote(id string) bool { return slices.Contains(remoteHidden, id) }

// remoteFiltered is keys without what a window reached through the relay
// cannot do. Detach and Quit are the desk's to choose -- a phone's window
// closing never stopped anything, and nothing on the phone could start the
// agents again -- and the server refuses both from there. Helper apps are the
// same: they install a program on, and open a browser on, the desk's machine.
//
// The two above go on being said as they were: Offered anyway, Quit
// asked whether to stop every agent only for the answer to be no.
func remoteFiltered(keys []keyView) []keyView {
	out := make([]keyView, 0, len(keys))
	for _, k := range keys {
		if hiddenFromRemote(k.ID) {
			continue
		}
		out = append(out, k)
	}
	return out
}

// keyTableMsg tells every window the key table has changed -- a binding was
// remapped or reset -- so its palette, its tooltips and its keydown handling
// all pick up the new binding without a reconnect. It carries the whole
// table, the way prefsMsg carries the whole of the preferences, so a window
// need not reconcile a partial change against what it already has.
//
// Its type is "keyTable" rather than "keys", which the API keys dialog's
// message already is.
type keyTableMsg struct {
	Type string    `json:"type"`
	Keys []keyView `json:"keys"`
	// KeyOverrides and KeysHidden are as in the hello.
	KeyOverrides map[string]string `json:"keyOverrides,omitempty"`
	KeysHidden   []string          `json:"keysHidden,omitempty"`
}

// keyBroadcastMu serialises broadcastKeys. Each broadcast reads the file and
// then sends, so two overlapping ones could send the older table last and leave
// a window on it. Run one at a time, the last to start reads the newest file.
var keyBroadcastMu sync.Mutex

// broadcastKeys tells every window what the key table now is, one copy per
// window since a window reached through the relay is sent fewer actions.
//
// When keybindings.json cannot be read, nothing is sent: a window keeps the
// table it has rather than being told the built-in one.
func (s *Server) broadcastKeys() {
	keyBroadcastMu.Lock()
	defer keyBroadcastMu.Unlock()
	if _, err := readOverrides(); err != nil {
		return
	}
	for _, cl := range s.clientList() {
		msg := keyTableMsg{Type: "keyTable", Keys: s.effectiveKeys(cl.limited())}
		msg.KeyOverrides, msg.KeysHidden = s.keyDeltas(cl.limited())
		data, err := json.Marshal(msg)
		if err != nil {
			return
		}
		cl.send(data)
	}
}

// prefsMsg tells every window that the preferences changed, so a second window
// does not go on offering a hint that was dismissed in the first.
type prefsMsg struct {
	Type  string      `json:"type"`
	Prefs store.Prefs `json:"prefs"`
}

// updatePrefs applies one change, asked for by window c, to the preferences
// and, where it changed anything, saves them and tells every window.
//
// The change is made to what is on disk, not to the copy read at start-up.
// Written back whole, that copy undid whatever else had changed the file
// since: with two instances running (-solo) whichever saved last put back the
// other's old settings, and a start-up read that failed left defaults in
// memory which the first save then wrote over every setting there was.
//
// For the same reason nothing is saved when what is on disk could not be read
// just now. That read gives the defaults, and the defaults with one change
// saved over the file stood in for every setting the user had: the file itself
// was moved aside and kept, but the window came back on the defaults at the
// next start, with nothing to say where the rest had gone.
func (s *Server) updatePrefs(c *controlClient, change func(*store.Prefs) bool) {
	s.updatePrefsThen(c, change, nil)
}

// prefsResult is how an attempt to change the preferences ended.
type prefsResult uint8

const (
	// prefsSaved: the change was made and is in the file.
	prefsSaved prefsResult = iota
	// prefsUnchanged: the preferences already said so, and nothing was written.
	prefsUnchanged
	// prefsFailed: the file could not be read or written, so nothing changed.
	prefsFailed
)

// updatePrefsThen is updatePrefs, and tells then how it went once the change is
// in the file and in force. then runs on the workspace goroutine and may be nil.
// A caller that records or reports the change waits for it, so that neither
// says a change was made that was not.
func (s *Server) updatePrefsThen(c *controlClient, change func(*store.Prefs) bool, then func(prefsResult)) {
	done := func(r prefsResult) {
		if then != nil {
			then(r)
		}
	}
	s.do(func() {
		if c != nil && !c.stillMay() {
			c.notify(e2eNotAllowed, true)
			done(prefsFailed)
			return
		}
		p, err := store.ReadPrefs()
		if err != nil {
			// Only the window that made the change is told. Every other window
			// has nothing to do about it, and a phone reached through the relay
			// would be shown an error for a hint dismissed on the desk.
			c.notify("Could not save the setting, because the settings saved before could not be read and saving now would write over them; it will not be kept after Flockdeck restarts: "+err.Error(), true)
			done(prefsFailed)
			return
		}
		// What each device may do is the running program's to say, not the
		// file's: the file may have been deleted or damaged since it was read.
		p.AdoptAccess(s.prefs)
		if !change(&p) {
			done(prefsUnchanged)
			return
		}
		if err := store.SavePrefs(p); err != nil {
			// Preferences are a convenience; failing to record one must not
			// interrupt what the person was actually doing. But the window has
			// already applied the change and said so, and it would go back at
			// the next start with nothing to say why -- so that is said now, to
			// the window that made it.
			c.notify("Could not save the setting, so it will not be kept after Flockdeck restarts: "+err.Error(), true)
			done(prefsFailed)
			return
		}
		s.prefs = p
		s.publishAccess()
		s.broadcastPrefs()
		done(prefsSaved)
	})
}

// updateAccess changes what paired devices may do. Unlike updatePrefs it applies
// the change in memory whether or not the file can be read or written: a
// restriction the person has just asked for is in force from that moment, and
// is never left unapplied because the disk said no. then is told how saving
// went (nil for saved) once the change is in force; c may be nil, for a change
// nobody asked for.
func (s *Server) updateAccess(change func(*store.Prefs) bool, then func(saveErr error)) {
	s.do(func() {
		p, readErr := store.ReadPrefs()
		if readErr != nil {
			// Start from what is in force. The unreadable file is not written
			// over, since it may still hold settings that can be recovered.
			p = s.prefs
		} else {
			p.AdoptAccess(s.prefs)
		}
		if !change(&p) {
			return
		}
		saveErr := readErr
		if readErr == nil {
			saveErr = store.SavePrefs(p)
		}
		if saveErr == nil {
			s.prefs = p
		} else {
			s.prefs.AdoptAccess(p)
		}
		s.publishAccess()
		s.broadcastPrefs()
		if then != nil {
			then(saveErr)
		}
	})
}

// updateAccessReport is updateAccess for a change whose caller must hear of
// every outcome. then is always called, on the workspace goroutine: applied says
// the change was made to the record in force, and saveErr why the file could not
// be written. A change that was not wanted (change returned false) is neither.
//
// keepIfUnsaved says what to do when the file cannot be written. A change that
// narrows what a device may do passes true and is applied anyway, as updateAccess
// does. One that widens it passes false and is dropped: a permission that the
// file does not show, or that the next start would lose, is not given.
func (s *Server) updateAccessReport(keepIfUnsaved bool, change func(*store.Prefs) bool, then func(applied bool, saveErr error)) {
	s.do(func() {
		p, readErr := store.ReadPrefs()
		if readErr != nil {
			p = s.prefs
		} else {
			p.AdoptAccess(s.prefs)
		}
		if !change(&p) {
			// Nothing to write, but what the file took away from p (a device it
			// no longer lets approve) is taken away from the record in force too.
			s.prefs.AdoptAccess(p)
			s.publishAccess()
			then(false, nil)
			return
		}
		saveErr := readErr
		if readErr == nil {
			saveErr = store.SavePrefs(p)
		}
		switch {
		case saveErr == nil:
			s.prefs = p
		case keepIfUnsaved:
			s.prefs.AdoptAccess(p)
		default:
			then(false, saveErr)
			return
		}
		s.publishAccess()
		s.broadcastPrefs()
		then(true, saveErr)
	})
}

// broadcastPrefs tells every window what the preferences now are. It runs on
// the workspace goroutine.
func (s *Server) broadcastPrefs() {
	for _, cl := range s.clientList() {
		data, err := json.Marshal(prefsMsg{Type: "prefs", Prefs: prefsFor(cl, s.prefs)})
		if err != nil {
			return
		}
		cl.send(data)
	}
	s.announceArtifacts()
}

// markHelpSeen records that the help has been opened, so the first-run welcome
// does not come back.
func (s *Server) markHelpSeen(c *controlClient) {
	s.updatePrefs(c, func(p *store.Prefs) bool {
		if h, ok := p.UI["helpSeen"]; ok && string(h) == "true" {
			return false
		}
		return p.SetUIValue(store.UIHelpSeen, true)
	})
}

// dismissTip records that an inline hint has been sent away for good.
func (s *Server) dismissTip(c *controlClient, id string) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return p.Dismiss(id) })
}

// setFontSize records the size the terminals are drawn at. The window used to
// keep it itself, in local storage, which forgot it on every run.
func (s *Server) setFontSize(c *controlClient, size int) {
	if size < 8 || size > 28 {
		return
	}
	s.updatePrefs(c, func(p *store.Prefs) bool { return p.SetUIValue(store.UIFontSize, size) })
}

// setPref sets one preference and reports whether that changed it.
func setPref[T comparable](field *T, v T) bool {
	if *field == v {
		return false
	}
	*field = v
	return true
}

// setNotifications records whether the window raises desktop notifications.
// The browser's own answer cannot stand in for this: it belongs to the page's
// origin, which changes with the port on every run.
func (s *Server) setNotifications(c *controlClient, off bool) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.NotificationsOff, off) })
}

// setScrollback records how many lines each terminal keeps, within what a
// window will accept.
func (s *Server) setScrollback(c *controlClient, lines int) {
	if lines < 1000 || lines > 200000 {
		return
	}
	s.updatePrefs(c, func(p *store.Prefs) bool { return p.SetUIValue(store.UIScrollback, lines) })
}

// setUpdates records whether the application checks for new releases, which
// could otherwise only be turned off with an environment variable.
func (s *Server) setUpdates(c *controlClient, off bool) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.UpdatesOff, off) })
}

// checkForUpdates answers the interface's manual "Check for updates" action.
// This package knows nothing of GitHub or releases -- that is OnCheckForUpdates,
// wired up by whatever started the server -- so all that is done here is
// running it and telling the window that asked what it found, since clicking
// the button is what asking to be told looks like.
func (s *Server) checkForUpdates(c *controlClient) {
	if s.OnCheckForUpdates == nil {
		c.notify("Checking for updates is not available in this build", true)
		return
	}
	message, isErr := s.OnCheckForUpdates()
	c.notify(message, isErr)
}

// resetTips brings back every inline hint that was dismissed, which could
// otherwise only be done by editing prefs.json.
func (s *Server) resetTips(c *controlClient) {
	s.updatePrefs(c, func(p *store.Prefs) bool {
		if len(p.DismissedTips) == 0 {
			return false
		}
		p.DismissedTips = nil
		return true
	})
}

// setCursorSteady records whether the terminal cursors blink, which was fixed
// in the source.
func (s *Server) setCursorSteady(c *controlClient, steady bool) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.CursorSteady, steady) })
}

// setScreenReader records whether the terminals keep a copy of their lines for
// a screen reader. Without it nothing an agent wrote could be read out at all.
func (s *Server) setScreenReader(c *controlClient, on bool) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.ScreenReader, on) })
}

// setCursorStyle records the shape of the terminal cursors. A block is the
// default and is kept as nothing, so a file written before there was a choice
// reads the same; a shape the terminals do not draw is refused.
func (s *Server) setCursorStyle(c *controlClient, style string) {
	switch style {
	case "block":
		style = ""
	case "", "bar", "underline":
	default:
		return
	}
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.CursorStyle, style) })
}

// setFontFamily records the typeface the terminals are drawn in; empty goes
// back to the default. It arrives from a text field, so anything longer than
// a font list could sensibly be is refused rather than kept.
func (s *Server) setFontFamily(c *controlClient, family string) {
	family = strings.TrimSpace(family)
	if len(family) > 200 {
		return
	}
	s.updatePrefs(c, func(p *store.Prefs) bool {
		if family == "" {
			// The default is kept as nothing.
			changed, _ := p.PatchUI(map[string]json.RawMessage{store.UIFontFamily: json.RawMessage("null")})
			return changed
		}
		return p.SetUIValue(store.UIFontFamily, family)
	})
}

// setUIPrefs merges a patch into the interface's own preferences (store.Prefs.UI).
// The server does not read what is in them. A patch outside the limits is refused,
// and the window that sent it is told why.
func (s *Server) setUIPrefs(c *controlClient, patch map[string]json.RawMessage) {
	if c.limited() {
		if kept := withoutDeskOnlyUI(patch); len(kept) != len(patch) {
			c.notify(uiDeskOnly, true)
			patch = kept
		}
	}
	if len(patch) == 0 {
		return
	}
	var refused error
	s.updatePrefsThen(c, func(p *store.Prefs) bool {
		changed, err := p.PatchUI(patch)
		if err != nil {
			refused = err
			return false
		}
		return changed
	}, func(prefsResult) {
		if refused != nil {
			c.notify("That setting was not kept: "+refused.Error(), true)
		}
	})
}

// deskOnlyUIKey says a key of the interface's preferences holds text the person
// wrote, and so is not sent to a window reached through the relay, nor taken from
// one. "tabs" and the keys under it ("tabs.names", "tabs.order", "tabs.archived")
// are the goal tabs: a name is often a task title, and the relay window has no
// goal tabs, since it is sent no team graph.
func deskOnlyUIKey(k string) bool { return k == "tabs" || strings.HasPrefix(k, "tabs.") }

// uiDeskOnly is what a window reached through the relay is told when it sets one.
const uiDeskOnly = "Goal tab names are kept on the machine Flockdeck runs on, not from a window reached through the relay"

// withoutDeskOnlyUI is ui without the desk-only keys, as a new map; ui itself is
// shared and is not changed.
func withoutDeskOnlyUI[V any](ui map[string]V) map[string]V {
	has := false
	for k := range ui {
		if deskOnlyUIKey(k) {
			has = true
			break
		}
	}
	if !has {
		return ui
	}
	out := make(map[string]V, len(ui))
	for k, v := range ui {
		if !deskOnlyUIKey(k) {
			out[k] = v
		}
	}
	return out
}

// railWidthMin and railWidthMax bound how wide the rail may be dragged or
// typed to: narrower and the names in it are not worth showing, wider and it
// is most of the window on anything but a very large one.
const (
	railWidthMin = 180
	railWidthMax = 480
)

// setRailExpanded records whether the rail is a panel of icons and names, or
// icons alone. The window used to keep this itself, in local storage, which
// forgot it on every run, like the font size above.
func (s *Server) setRailExpanded(c *controlClient, on bool) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.RailExpanded, on) })
}

// setRailWidth records how wide the rail is drawn while it is expanded,
// within what a window will still show something in.
func (s *Server) setRailWidth(c *controlClient, width int) {
	if width < railWidthMin || width > railWidthMax {
		return
	}
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.RailWidth, width) })
}

// setTheme records which palette the window is drawn in; a theme the window
// does not draw is refused rather than kept.
func (s *Server) setTheme(c *controlClient, theme string) {
	switch theme {
	case "dark":
		theme = ""
	case "", "light", "system":
	default:
		return
	}
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.Theme, theme) })
}

// setAccentColor records which of the fixed swatches the window's accent is;
// a colour outside that set would go illegible against one palette or the
// other and is refused. "" is the default, the mark's cyan.
func (s *Server) setAccentColor(c *controlClient, color string) {
	switch color {
	case "", "blue", "purple", "green", "orange", "pink":
	default:
		return
	}
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.AccentColor, color) })
}

// setAutoReviewDefault records the value Pane.AutoReview starts at for a pane
// with no parent. See Prefs.AutoReviewDefault.
func (s *Server) setAutoReviewDefault(c *controlClient, on bool) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.AutoReviewDefault, on) })
}

// setJevStatus records whether the last lines of a pane's output may be sent
// to TypeSafe's Jev to help read the status of panes that report none. See
// Prefs.JevStatus: the default is off, and only an explicit "on" turns it on.
func (s *Server) setJevStatus(c *controlClient, on bool) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.JevStatus, on) })
}

// setWakeSwitch turns typed wake on or off for everything (Kind "global"), for
// an agent type (Kind "agent", ID the agent id) or for one pane (Kind "pane",
// ID the pane id), and opts an agent type in or out of being typed the message
// text (Kind "text", ID the agent id). Text is "on" or "off"; anything else is ignored, so a
// malformed command can only leave things as they are. Whether wake may type
// into a terminal is the desk's to say, so a window reached through the relay is
// refused, switching off included, and told so; the window has already moved
// its switch, so it is sent the preferences as they stand. The wake service
// reads the file, so nothing else needs telling.
func (s *Server) setWakeSwitch(c *controlClient, cmd command) {
	if c.limited() {
		c.notify("Typed wake can only be changed on the machine Flockdeck runs on, not from a window reached through the relay", true)
		s.do(func() { c.sendJSON(prefsMsg{Type: "prefs", Prefs: prefsFor(c, s.prefs)}) })
		return
	}
	if cmd.Text != "on" && cmd.Text != "off" {
		return
	}
	// Kind "text" opts an agent type in to being typed the message text. Only an
	// agent whose catalog entry offers it may be opted in; turning it off is
	// always allowed.
	if cmd.Kind == store.WakeText && cmd.Text == "on" {
		if spec, ok := agent.Load().Find(cmd.ID); !ok || !spec.OffersWakeText() {
			c.notify("Typed message text is only offered for agents that cannot run commands, and "+cmd.ID+" is not one", true)
			return
		}
	}
	s.updatePrefsThen(c, func(p *store.Prefs) bool { return p.SetWake(cmd.Kind, cmd.ID, cmd.Text == "on") }, func(r prefsResult) {
		if r == prefsFailed {
			return
		}
		// Only the global switch lifts a damaged file's hold. A switch for one
		// agent type or pane says nothing about the rest, and the global switch
		// that was in the damaged file is gone. Setting it counts even when it
		// changes nothing: after damage the defaults are all on, so "on" is no
		// change and is still the user's answer.
		if cmd.Kind == store.WakeGlobal {
			store.ClearWakeDamaged()
		} else if _, err := store.ReadWake(); errors.Is(err, store.ErrPrefsDamaged) {
			c.notify("Wake is still held off everywhere, because the preferences file was damaged. Set the global switch to say whether you want it on", true)
		}
		s.ws.WakeSettingsChanged()
	})
}

// setConflictRadar records whether the header may name another pane whose work
// would conflict with this one's. See Prefs.ConflictRadar: the default is off,
// only an explicit "on" turns it on, and it sends no terminal output
// anywhere, unlike the Jev setting, so a window reached through the relay may
// change it too. Turning it on does put pane names, branches and file paths in
// the state push to every window. It kicks a refresh at once, rather than
// waiting for the next one, so that the chips come down as soon as it is
// turned off.
func (s *Server) setConflictRadar(c *controlClient, on bool) {
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.ConflictRadar, on) })
	s.RefreshGitNow()
}

// setStatusLine records when a Claude pane's status line is routed through
// Flockdeck. It takes effect for a pane when it next starts, which is when
// its settings are written; a mode the panes do not know is refused.
func (s *Server) setStatusLine(c *controlClient, mode string) {
	switch mode {
	case "auto":
		mode = ""
	case "", "on", "off":
	default:
		return
	}
	s.updatePrefs(c, func(p *store.Prefs) bool { return setPref(&p.Spend.StatusLine, mode) })
}

// setPanes records which kind of pane a new pane of an agent that has both
// starts as: "structured", "terminal", or "default" to follow the default (see
// store.Prefs.StructuredOn). It changes new panes only. A running pane is not
// ended, and a pane restarted keeps the kind it was. A window reached through
// the relay is refused: on an install a phone can reach, the default is
// terminal because a phone cannot yet answer a structured pane's prompts, and
// turning structured on is the desk's to decide.
func (s *Server) setPanes(c *controlClient, choice string) {
	if c.limited() {
		c.notify("Which kind of pane new panes start as can only be changed on the machine Flockdeck runs on, not from a window reached through the relay", true)
		s.do(func() { c.sendJSON(prefsMsg{Type: "prefs", Prefs: prefsFor(c, s.prefs)}) })
		return
	}
	if choice == "default" {
		choice = ""
	}
	if choice != "" && choice != store.PanesStructured && choice != store.PanesTerminal {
		return
	}
	s.updatePrefsThen(c, func(p *store.Prefs) bool { return p.SetPanes(choice) }, func(r prefsResult) {
		if r == prefsFailed {
			return
		}
		// The catalog reads the choice when it is loaded, so the picker and the
		// next new pane see it at once.
		s.ws.ReloadAgents()
		s.probeAgents(s.ws.ActiveRoot())
	})
}

// /help.json and the hello's whole key table stay for one release, for windows
// that read the pages and the table from the server; the page that ships with
// this one reads help.json and keys.json from /assets/ (see ui/help) and takes
// only the changes from the hello. After the release both go.
//
// helpBody and treeBody are what /help.json answers with, and with ?form=tree,
// encoded the first time each is asked for from Config.HelpJSON. The pages are
// rendered once already and never change while the program runs; encoding them afresh for
// every request cost half a millisecond and half a megabyte each time, for the
// same bytes.
func (s *Server) helpBody() ([]byte, error) { return s.helpOnce(false) }
func (s *Server) treeBody() ([]byte, error) { return s.helpOnce(true) }

// handleHelp serves the rendered help pages to an authorised window.
func (s *Server) handleHelp(w http.ResponseWriter, r *http.Request) {
	if !s.authorised(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// One address for both interfaces: through the relay a new path would have
	// to be allowed there first, and a query is not a new path.
	body, packKey := s.helpBody, "/help.json"
	if r.URL.Query().Get("form") == "tree" {
		body, packKey = s.treeBody, "/help.json?form=tree"
	}
	data, err := body()
	if err != nil {
		http.Error(w, "the help pages could not be rendered", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// Compiled in, so it cannot change while this process runs -- but a cache
	// outlives the process. Through the relay this address is the same from
	// one run to the next, so a window opened within the hour after an upgrade
	// was handed the last version's pages, naming keys and dialogs that had
	// since changed. It is fetched once per page load, over loopback or a link
	// that is carrying a whole terminal anyway.
	w.Header().Set("Cache-Control", "no-store")
	// A fifth of the size gzipped, for the reason the assets are: through the
	// relay the window is often a phone, and the first one opens the help
	// unasked.
	if fromRemote(r) && acceptsGzip(r) {
		if packed, ok := gzipped(packKey, func() ([]byte, error) { return data, nil }); ok {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Vary", "Accept-Encoding")
			data = packed
		}
	}
	_, _ = w.Write(data)
}
