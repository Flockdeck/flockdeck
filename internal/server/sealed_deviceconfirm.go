package server

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/jmwri/flockdeck/internal/e2e"
	"github.com/jmwri/flockdeck/internal/record"
	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

// A tier C command with no window open at the desk (API 2.1, cap
// sealedDeviceConfirm). A window at the desk, when one is open, is asked as
// before (sealed_confirm.go). Otherwise:
//
//   - If another device is eligible (a full device with Control agents on, whose
//     usual key is verified), it is asked, and the device that made the request
//     cannot answer.
//   - Otherwise the requesting socket is asked, and the host takes no yes until
//     deviceSelfDelay has passed. A no is taken at once.
//
// Whether another device exists is read from this machine's record of who may
// control agents, so a device the relay leaves out of its roster, or lists with
// another key, still counts and simply cannot answer. Those records are pruned
// from a roster only when this machine asks for the device list (remoteDevices),
// never for a request that came through the relay. The limit of that: if the
// relay lies while the desk itself refreshes the list (the Remote dialog, which
// also polls while a pairing code is showing, or a change made at the desk), the
// device's records are removed and a later request can be self-confirmed. A
// device the desk took the verification from does not count. If the roster or the preferences cannot be
// read, nothing is asked and nothing runs. There is no fallback from a second
// device to the requester.
//
// Each socket that is asked gets its own random nonce, good for one answer and
// gone when the socket closes. Everything is looked at again at the yes: the
// requester's right and key, who is eligible, the answering socket, and what was
// shown (pinHolds).
//
// None of this stops a relay that alters the code the phone runs, or somebody
// holding an unlocked phone. The delay is for a mistaken tap, and gives the push
// sent to the other full devices at the ask time to be seen.

const (
	// deviceSelfDelay is how long the host takes no yes from the device that
	// asked for itself.
	deviceSelfDelay = 30 * time.Second
	// deviceSelfLife and deviceOtherLife are how long a question waits for the
	// requester, and for another device (which may have to be fetched).
	deviceSelfLife  = 2 * time.Minute
	deviceOtherLife = 5 * time.Minute
)

// Who a request is waiting on, in a gitConfirm's "by".
const (
	byDesk   = "desk"
	byDevice = "device"
	bySelf   = "self"
)

// deviceConfirmEarly is the state of a deviceConfirm that says a yes came before
// the delay was over; the question is still open.
const deviceConfirmEarly = "early"

const (
	reasonRoster      = "the list of paired devices could not be read"
	reasonUnshown     = "redaction would change what a device is shown"
	deviceOnlyYes     = "That answer is given from a paired device on the sealed connection"
	deviceYesGone     = "That request has run out"
	deviceSelfPush    = "A paired device confirmed its own request"
	deviceSelfAskPush = "A paired device is confirming its own request"
)

// deviceConfirmMsg is the question put to a paired device, and the news of how
// it went. It is sent on /ws/sealed only.
type deviceConfirmMsg struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	State string `json:"state"` // "ask", "early" or "done"
	Nonce string `json:"nonce,omitempty"`
	// Action, Device (the name of the device that asked), DeviceID (its id) and
	// Summary are what the desk would be shown.
	Action   string `json:"action"`
	Device   string `json:"device,omitempty"`
	DeviceID string `json:"deviceId,omitempty"`
	Summary  string `json:"summary,omitempty"`
	// Self says the device asked is the one that made the request. NotBeforeMS is
	// how long from this message until a yes is taken.
	Self        bool   `json:"self"`
	NotBeforeMS int    `json:"notBeforeMs,omitempty"`
	ExpiresMS   int    `json:"expiresMs,omitempty"`
	Outcome     string `json:"outcome,omitempty"`
}

// deviceAsk is the part of a deskConfirm that a device answers. It is nil for a
// question put to the desk, which no device can answer.
type deviceAsk struct {
	self      bool
	notBefore time.Time
	summary   string
	// eligible is who may answer: device id to the hash of its usual key. For a
	// self-confirm it is empty, and only the asking socket may.
	eligible map[string]string
	// nonces is the nonce each asked socket was given. It is written only under
	// deskConfirmState.mu while the question is in the map.
	nonces map[*controlClient]string
}

// rosterNow is the account's devices as the relay lists them now. A test
// replaces it with s.rosterDevices.
func (s *Server) rosterNow(ctx context.Context) ([]remote.Device, error) {
	if s.rosterDevices != nil {
		return s.rosterDevices(ctx)
	}
	cl, err := s.remoteClient()
	if err != nil {
		return nil, err
	}
	r, err := cl.Devices(ctx)
	if err != nil {
		return nil, err
	}
	return r.Devices, nil
}

func rosterKeyHash(d remote.Device) string {
	pub, err := e2e.DecodePublicKey(d.PublicKey)
	if err != nil {
		return ""
	}
	return store.KeyHash(pub.Bytes())
}

// otherConfirmers looks for devices other than requester that hold Control
// agents. exists says there is at least one, so the requester may not confirm
// for itself; answerable is those that could answer now, by key hash. It fails
// rather than guess: no roster, a requester the roster does not list with the
// key its socket proved, or preferences that cannot be read.
func (s *Server) otherConfirmers(requester string, key []byte) (answerable map[string]string, exists bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.sealed.timings().roster)
	defer cancel()
	devices, err := s.rosterNow(ctx)
	if err != nil {
		return nil, false, err
	}
	listed := make(map[string]remote.Device, len(devices))
	for _, d := range devices {
		listed[d.ID] = d
	}
	reqHash := store.KeyHash(key)
	if me, ok := listed[requester]; !ok || reqHash == "" || rosterKeyHash(me) != reqHash {
		return nil, false, errors.New("the relay does not list the asking device with its key")
	}
	t := s.access.Load()
	if t == nil || t.prefs.AccessUnknown() {
		return nil, false, errors.New("what each device may do is not known")
	}
	file, readable := s.approveFileDevices()
	if !readable {
		return nil, false, errors.New("the preferences file cannot be read")
	}
	holds := func(a store.DeviceAccess) bool {
		return a.EffectiveRole() == store.RoleFull && a.Control && a.ControlKey != ""
	}
	v := s.deviceVerifier()
	answerable = map[string]string{}
	for id, a := range t.prefs.Devices {
		if id == requester || !holds(a) || !holds(file[id]) {
			continue
		}
		d, ok := listed[id]
		if !ok || rosterKeyHash(d) != a.ControlKey {
			// Cannot answer, but still counts.
			exists = true
			continue
		}
		pub, perr := e2e.DecodePublicKey(d.PublicKey)
		if perr != nil || v == nil || v.DeviceVerifyState(id, approveKeyOrigin, pub.Bytes()) != remote.Verified {
			// The key is the one the right was given for, and the desk no longer
			// marks it verified: that is a decision made here.
			continue
		}
		exists = true
		// The same key under a second id is the same browser, not a second one.
		if a.ControlKey != reqHash && file[id].ControlKey == a.ControlKey {
			answerable[id] = a.ControlKey
		}
	}
	return answerable, exists, nil
}

// askDeviceGit puts q, which no window at the desk can be asked, to another
// device or to the requester. q is filled in but for its expiry, timer and ask.
// It returns the refusal state and reason, or "" when the question is open.
func (s *Server) askDeviceGit(q *deskConfirm, summary string, answerable map[string]string, self bool) (string, string) {
	// A device is sent every string redacted, so a summary redaction would change
	// is not what would run.
	if record.Redact(summary) != summary {
		return confirmBad, reasonUnshown
	}
	tm := s.sealed.timings()
	now := time.Now()
	life := tm.otherLife
	d := &deviceAsk{self: self, summary: summary, eligible: answerable, nonces: map[*controlClient]string{}}
	if self {
		life = tm.selfLife
		d.notBefore, d.eligible = now.Add(tm.selfDelay), nil
	}
	q.expires, q.dev = now.Add(life), d
	id := q.id
	q.timer = time.AfterFunc(life, func() { s.settleConfirm(id, confirmExpired) })
	if !s.deskConfirms.add(q) {
		q.timer.Stop()
		return confirmBusy, ""
	}
	by := byDevice
	if self {
		by = bySelf
	}
	s.approvals.auditAsync(auditEvent{Event: "sealed-git", Device: q.device, DeviceName: q.name, Kind: q.cmd.Cmd, Reason: "asked-" + by})
	q.c.sendJSON(gitConfirmMsg{Type: "gitConfirm", Req: clampReq(q.cmd.Req), ID: id, Cmd: q.cmd.Cmd, State: confirmWaiting, ExpiresMS: int(life / time.Millisecond), By: by})
	if self {
		s.offerDeviceConfirms(q.c)
		asker := q.device
		s.pushConfirm(func(device string) bool {
			return device != asker && s.deviceAccess(device).EffectiveRole() == store.RoleFull
		}, deviceSelfAskPush, q.name+" asks to "+q.action+" and can confirm it itself")
		return "", ""
	}
	for _, w := range s.clientList() {
		s.offerDeviceConfirms(w)
	}
	s.pushConfirm(func(device string) bool { _, ok := answerable[device]; return ok },
		"Confirmation waiting", q.name+" asks to "+q.action+". Open the app to answer")
	return "", ""
}

// mayAnswer reports whether the socket of c may be asked q. The caller holds
// deskConfirmState.mu or owns q.
func (q *deskConfirm) mayAnswer(c *controlClient) bool {
	l := c.sealed
	if q.dev == nil || l == nil {
		return false
	}
	if q.dev.self {
		return l == q.link
	}
	hash := q.dev.eligible[l.device]
	return l.device != q.device && hash != "" && store.KeyHash(l.key) == hash
}

// offerDeviceConfirms sends c every open question its socket may answer and has
// not been sent. It is called when a question is made and when a sealed socket
// opens, so a device that was away when it was made can still answer.
func (s *Server) offerDeviceConfirms(c *controlClient) {
	l := c.sealed
	if l == nil || !l.mayAct() {
		return
	}
	d := &s.deskConfirms
	// Sent under the lock, so that the news a question is done cannot overtake it.
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for _, q := range d.by {
		if !q.mayAnswer(c) || q.dev.nonces[c] != "" || !now.Before(q.expires) {
			continue
		}
		nonce, err := randomHex(16)
		if err != nil {
			continue
		}
		q.dev.nonces[c] = nonce
		c.sendJSON(deviceConfirmMsg{Type: "deviceConfirm", ID: q.id, State: "ask", Nonce: nonce, Action: q.action,
			Device: tidy(q.name), DeviceID: q.device, Summary: q.dev.summary, Self: q.dev.self,
			NotBeforeMS: msUntil(q.dev.notBefore, now), ExpiresMS: msUntil(q.expires, now)})
	}
}

// msUntil is the whole milliseconds from now to at, rounded up, or 0.
func msUntil(at, now time.Time) int {
	if !at.After(now) {
		return 0
	}
	return int((at.Sub(now) + time.Millisecond - 1) / time.Millisecond)
}

// doneDevices tells every device that was asked q how it ended.
func (q *deskConfirm) doneDevices(outcome string) {
	if q.dev == nil {
		return
	}
	for w := range q.dev.nonces {
		w.sendJSON(deviceConfirmMsg{Type: "deviceConfirm", ID: q.id, State: "done", Action: q.action, Self: q.dev.self, Outcome: outcome})
	}
}

// answerDeviceConfirm is deviceConfirmAnswer: a device says yes (On) or no to the
// question ID with the nonce its socket was given. Anything that does not match
// is ignored and leaves the question open.
func (s *Server) answerDeviceConfirm(c *controlClient, cmd command) {
	l := c.sealed
	if l == nil {
		c.notify(deviceOnlyYes, true)
		return
	}
	d := &s.deskConfirms
	d.mu.Lock()
	q := d.by[cmd.ID]
	now := time.Now()
	if q == nil || q.dev == nil || cmd.Nonce == "" || q.dev.nonces[c] != cmd.Nonce || !q.mayAnswer(c) || !now.Before(q.expires) {
		d.mu.Unlock()
		c.notify(deviceYesGone, true)
		return
	}
	if cmd.On && q.dev.self && now.Before(q.dev.notBefore) {
		c.sendJSON(deviceConfirmMsg{Type: "deviceConfirm", ID: q.id, State: deviceConfirmEarly, Action: q.action, Self: true, NotBeforeMS: msUntil(q.dev.notBefore, now)})
		d.mu.Unlock()
		return
	}
	// Taken under the same lock as the checks: one answer, once.
	delete(d.by, q.id)
	if q.timer != nil {
		q.timer.Stop()
	}
	d.mu.Unlock()

	who := "allowed-device"
	if q.dev.self {
		who = "allowed-self"
	}
	if !cmd.On {
		s.approvals.auditAsync(auditEvent{Event: "sealed-git-answer", Device: l.device, DeviceName: l.name, Kind: q.cmd.Cmd, Reason: confirmDenied})
		s.finishConfirm(q, confirmDenied)
		return
	}
	// The requester, the answerer and who is eligible, all looked at again now.
	ok := q.link.mayAct() && q.link.keyIs(q.key) && l.mayAct()
	if ok {
		answerable, exists, err := s.otherConfirmers(q.device, q.key)
		switch {
		case err != nil:
			ok = false
		case q.dev.self:
			// A second device allowed since the ask is the one that must answer.
			ok = !exists
		default:
			ok = answerable[l.device] == store.KeyHash(l.key)
		}
	}
	if !ok {
		s.finishConfirm(q, confirmOff)
		return
	}
	if !s.pinHolds(q) {
		s.finishConfirm(q, confirmMoved)
		return
	}
	// The roster and git reads above took time.
	if !q.link.mayAct() || !l.mayAct() {
		s.finishConfirm(q, confirmOff)
		return
	}
	s.sealed.device(q.device).noteAllowed()
	// Written with the device that answered, and whether it was the one that asked.
	s.approvals.auditAsync(auditEvent{Event: "sealed-git-answer", Device: l.device, DeviceName: l.name, Kind: q.cmd.Cmd, Reason: who})
	s.approvals.auditAsync(auditEvent{Event: "sealed-git", Device: q.device, DeviceName: q.name, Kind: q.cmd.Cmd, Reason: who})
	q.c.confirmState(q.cmd, q.id, confirmAllowed, 0)
	q.doneDevices(confirmAllowed)
	if q.dev.self {
		asker := q.device
		s.pushConfirm(func(device string) bool { return device != asker }, deviceSelfPush, q.name+" confirmed its own "+q.action)
	}
	s.runGitAction(q.c, q)
}

// pushConfirm sends a push about a confirmation to the devices to selects. It
// follows the push settings: none when pushes are off, and no device or action
// when they are anonymous.
func (s *Server) pushConfirm(to func(device string) bool, title, body string) {
	go func() {
		defer s.survive("sending a push about a confirmation")
		p, ok := ask(s, func() store.PushPrefs { return s.prefs.Push })
		if !ok || p.Off {
			return
		}
		// A tap opens this desktop's own page, where the phone holds the sealed
		// socket the card arrives on.
		n := remote.Notification{Title: title, Body: tidy(body), URL: "/", Tag: "flockdeck-confirm"}
		if ra := s.remoteAccess(); ra != nil {
			if st, ok := ra.Status(); ok && st.HostID != "" {
				n.URL, n.Tag = "/d/"+url.PathEscape(st.HostID), "flockdeck-confirm-"+st.HostID
			}
		}
		if p.Anonymous {
			n.Body = ""
		}
		notify := func(id string) (remote.Notification, bool) {
			if !to(id) || !s.mayPush(id) {
				return remote.Notification{}, false
			}
			return n, true
		}
		ctx, cancel := context.WithTimeout(context.Background(), remoteCallTimeout)
		defer cancel()
		if s.confirmPush != nil {
			s.confirmPush(ctx, notify)
			return
		}
		cl, err := s.remoteClient()
		if err != nil {
			return
		}
		_, err = cl.PushTo(ctx, notify)
		s.pushOutcome(err)
	}()
}
