// Package push sends web push notifications to paired devices when a session
// waits, finishes or fails (section 8.8 of the remote channel specification).
//
// A notification has no content at all. This package is given session events
// and passes on only an endpoint: no project, command or session text can
// leave through it. The browser's service worker shows fixed text.
package push

import (
	"context"
	"errors"
	"io"
	"log"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/internal/tunnel"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Relay posts the notifications. The tunnel implements it.
type Relay interface {
	PushKey(ctx context.Context) (string, error)
	Push(ctx context.Context, endpoint string) (gone bool, err error)
}

// Devices holds the subscriptions. trust.Store implements it.
type Devices interface {
	PushDevices() []trust.PushDevice
	SetPush(id string, sub *trust.PushSub) error
	IsOwner(id string) bool
}

const (
	// between is the least time between two notifications to one device. The
	// browser shows only the latest, so more would only buzz.
	between = time.Minute
	// atDesk is how long a push waits while an Owner window has the focus:
	// the person is likely to answer there, and the phone is then not told.
	atDesk = 30 * time.Second
	// helperSettle is how long a helper whose turn ended must stay done to be
	// pushed: most of its turns end with its lead sending the next at once,
	// which is the lead's to read, not the person's.
	helperSettle = 20 * time.Second
	// betweenTests bounds "Send test".
	betweenTests = 5 * time.Second
	// betweenWatchTests bounds the tests of all watching devices together. The
	// relay counts every push against the account's limit, which the
	// notifications themselves need.
	betweenWatchTests = time.Minute
	maxEndpoint       = 1024
	sendLimit         = 20 * time.Second
	// A notification the relay could not take is sent again after
	// firstRetry, then twice as long each time up to maxRetry, and dropped
	// giveUp after the first try: by then it says nothing current.
	firstRetry = 5 * time.Second
	maxRetry   = time.Minute
	giveUp     = 3 * time.Minute
)

type kind int

// viewer is what a connection has on screen, and whose screen it is. What an
// Owner window or the machine's own has on screen is seen by the person, so
// nobody is told of it. A Watch device's screen stands only for that device:
// it cannot keep a session from another device.
type viewer struct {
	device   string // the caller, trust.Shell for the machine's own windows
	everyone bool
	sessions []string
	// focused is a window with the focus: someone is at it.
	focused bool
}

// maxShowing is how many sessions one window counts as on screen, and
// maxSessionID how long an id may be; more are not kept.
const (
	maxShowing   = 64
	maxSessionID = 128
)

// told is a device and a kind of notification, which has its own minute.
type told struct {
	device string
	what   kind
}

const (
	waiting kind = iota
	finished
	failed
	// helperDone is a helper finishing: its work is there to review.
	helperDone
	// limited is a session that ran out of Anthropic usage. A tap opens
	// Flockdeck, which asks whether to continue locally or wait: a push
	// carries nothing, so it cannot offer the choice itself.
	limited
	// emailPaired is a device added by email, told to every Owner device
	// whatever its switches say, so that it can be removed at once.
	emailPaired
)

// Service watches the sessions and notifies.
type Service struct {
	devices Devices
	log     *log.Logger
	now     func() time.Time
	// sleep waits d, false once ctx ends. Replaced by tests.
	sleep func(ctx context.Context, d time.Duration) bool
	// ctx ends the retries, on Close.
	ctx  context.Context
	stop context.CancelFunc

	mu     sync.Mutex
	relay  Relay
	states map[string]proto.SessionState // by session
	// stuckLong is the sessions marked as maybe stuck for ten minutes.
	stuckLong map[string]bool
	// about is the sessions a push held for a device is for, so that it goes
	// only if one of them is still as it was told.
	about map[told]map[string]bool
	sent  map[told]time.Time // when a push of a kind last went to a device
	busy  map[told]bool      // a push of a kind is waiting its turn or being sent
	// showing is what each connection has on screen, by push.showing.
	showing map[*api.Conn]viewer
	tested  map[string]time.Time
	// watchTested is the last test any watching device asked for.
	watchTested time.Time
	wg          sync.WaitGroup
}

// New makes a service that sends nothing until SetRelay.
func New(devices Devices, logger *log.Logger) *Service {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Service{devices: devices, log: logger, now: time.Now, sleep: sleep, ctx: ctx, stop: stop,
		states: map[string]proto.SessionState{}, stuckLong: map[string]bool{}, about: map[told]map[string]bool{}, sent: map[told]time.Time{}, busy: map[told]bool{}, showing: map[*api.Conn]viewer{}, tested: map[string]time.Time{}}
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// SetRelay says who posts.
func (s *Service) SetRelay(r Relay) {
	s.mu.Lock()
	s.relay = r
	s.mu.Unlock()
}

// Observe is given every event the host broadcasts. It does not wait for the
// network.
func (s *Service) Observe(event string, data any) {
	var id, parent string
	var state proto.SessionState
	var code *int
	stuck := false
	switch e := data.(type) {
	case proto.Session:
		id, parent, state, code, stuck = e.ID, e.ParentID, e.State, e.ExitCode, e.StuckLong
	case proto.SessionExited:
		id, state, code = e.ID, proto.StateExited, &e.ExitCode
		if e.Ended {
			code = nil
		}
	default:
		return
	}
	s.mu.Lock()
	old, wasStuck := s.states[id], s.stuckLong[id]
	if event == "session.exited" {
		delete(s.states, id)
		delete(s.stuckLong, id)
	} else {
		s.states[id] = state
		if stuck {
			s.stuckLong[id] = true
		} else {
			delete(s.stuckLong, id)
		}
	}
	s.mu.Unlock()
	// A session that may have been stuck for ten minutes needs the person as
	// one that waits does: only they can end or restart it.
	if stuck && !wasStuck {
		s.notify(waiting, id)
		return
	}
	if old == state {
		return
	}
	switch {
	case state == proto.StateWaiting:
		s.notify(waiting, id)
	case state == proto.StateLimited:
		s.notify(limited, id)
	case state == proto.StateFinished && parent != "":
		s.notify(helperDone, id)
	case state == proto.StateFinished:
		s.notify(finished, id)
	case state == proto.StateExited && code != nil && *code != 0:
		s.notify(failed, id)
	}
}

// EmailPaired tells the Owner devices that a device was added by email. The
// push carries nothing, as every push; the device shows the notice on a tap.
func (s *Service) EmailPaired() { s.notify(emailPaired, "") }

func wants(k proto.PushKinds, what kind) bool {
	return what == waiting && k.Waiting || what == finished && k.Finished || what == failed && k.Error ||
		what == helperDone && (k.HelpersOn() || k.Finished) || what == limited && k.LimitedOn() || what == emailPaired
}

// notify has each device that wants this kind told about session. A device
// told of this kind within the last minute is told when the minute is up, and
// one already waiting its turn or being told is not told twice: the browser
// shows only the latest, and a notification has no content of its own.
// A device is not told of a session, waiting, finished, failed or out of
// usage, while it, an Owner window or the machine has it on screen: the
// person already sees it.
func (s *Service) notify(what kind, session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.relay == nil || s.ctx.Err() != nil {
		return
	}
	relay, now := s.relay, s.now()
	devices := s.devices.PushDevices()
	s.forgetGoneLocked(devices)
	for _, d := range devices {
		k := told{d.ID, what}
		if !wants(d.Sub.Kinds, what) || session != "" && s.shownLocked(session, d.ID) || what == emailPaired && !s.devices.IsOwner(d.ID) {
			continue
		}
		if session != "" {
			if s.about[k] == nil {
				s.about[k] = map[string]bool{}
			}
			s.about[k][session] = true
		}
		if s.busy[k] {
			continue
		}
		s.busy[k] = true
		s.wg.Add(1)
		delay := max(0, between-now.Sub(s.sent[k]))
		if session != "" && what != failed && s.atDeskLocked() {
			delay = max(delay, atDesk)
		}
		if what == helperDone {
			delay = max(delay, helperSettle)
		}
		go s.deliver(relay, k, delay)
	}
}

// forgetGoneLocked drops what is kept for devices no longer listed, so that
// devices removed or turned off do not pile up.
func (s *Service) forgetGoneLocked(devices []trust.PushDevice) {
	listed := func(id string) bool {
		return slices.ContainsFunc(devices, func(d trust.PushDevice) bool { return d.ID == id })
	}
	maps.DeleteFunc(s.sent, func(k told, _ time.Time) bool { return !listed(k.device) })
	maps.DeleteFunc(s.tested, func(id string, _ time.Time) bool { return !listed(id) })
}

// shownLocked is whether the session is on a screen that stands for device.
func (s *Service) shownLocked(session, device string) bool {
	for _, v := range s.showing {
		if (v.everyone || v.device == device) && slices.Contains(v.sessions, session) {
			return true
		}
	}
	return false
}

// atDeskLocked is whether a window that stands for everyone has the focus.
func (s *Service) atDeskLocked() bool {
	for _, v := range s.showing {
		if v.everyone && v.focused {
			return true
		}
	}
	return false
}

// stillDue is whether a push held for a while still has something to say to
// device: a session still in the state it was told for, and not on a screen
// that stands for device. A failure or a device added by email stays due.
func (s *Service) stillDue(device string, what kind) bool {
	var due func(id string, state proto.SessionState) bool
	switch what {
	case waiting:
		due = func(id string, state proto.SessionState) bool { return state == proto.StateWaiting || s.stuckLong[id] }
	case limited:
		due = func(_ string, state proto.SessionState) bool { return state == proto.StateLimited }
	case finished, helperDone:
		// One of the sessions it was held for still at rest, not another.
		k := told{device, what}
		due = func(id string, state proto.SessionState) bool { return state == proto.StateFinished && s.about[k][id] }
	default:
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, state := range s.states {
		if due(id, state) && !s.shownLocked(id, device) {
			return true
		}
	}
	return false
}

// show keeps what a connection has on screen until it closes.
func (s *Service) show(c *api.Conn, v viewer) {
	v.sessions = slices.DeleteFunc(slices.Clone(v.sessions), func(id string) bool { return id == "" || len(id) > maxSessionID })
	v.sessions = v.sessions[:min(len(v.sessions), maxShowing)]
	s.mu.Lock()
	defer s.mu.Unlock()
	_, known := s.showing[c]
	s.showing[c] = v
	if known || c == nil {
		return
	}
	go func() {
		defer guard.Recover("forgetting a window shown a notification")
		<-c.Context().Done()
		s.mu.Lock()
		delete(s.showing, c)
		s.mu.Unlock()
	}()
}

// deliver sends one notification to a device once delay has passed, again
// with backoff while the relay cannot take it, and marks it sent once it went.
// Nothing is said while remote access is off, nor once the device no longer
// wants this kind, nor, after a delay, of what has been dealt with meanwhile.
func (s *Service) deliver(relay Relay, k told, delay time.Duration) {
	defer guard.Recover("delivering a notification")
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		delete(s.busy, k)
		delete(s.about, k)
		s.mu.Unlock()
	}()
	if delay > 0 && (!s.sleep(s.ctx, delay) || !s.stillDue(k.device, k.what)) {
		return
	}
	id, what := k.device, k.what
	start, wait := s.now(), firstRetry
	for {
		// Read again each time: the device may have gone, subscribed anew, or
		// turned this kind off while the relay was away.
		d, ok := s.device(id)
		if !ok || !wants(d.Sub.Kinds, what) {
			return
		}
		ctx, cancel := context.WithTimeout(s.ctx, sendLimit)
		err := s.send(ctx, relay, d)
		cancel()
		switch {
		case err == nil:
			s.mu.Lock()
			s.sent[k] = s.now()
			s.mu.Unlock()
			return
		case errors.Is(err, tunnel.ErrDisabled), s.ctx.Err() != nil:
			return
		case !temporary(err) || s.now().Sub(start) >= giveUp:
			s.log.Printf("push: %v", err)
			return
		}
		if !s.sleep(s.ctx, wait) {
			return
		}
		wait = min(wait*2, maxRetry)
	}
}

// temporary is an error of a push that may go through later.
func temporary(err error) bool {
	var t interface{ Temporary() bool }
	return errors.As(err, &t) && t.Temporary()
}

// device is the subscription of a device now.
func (s *Service) device(id string) (trust.PushDevice, bool) {
	for _, d := range s.devices.PushDevices() {
		if d.ID == id {
			return d, true
		}
	}
	return trust.PushDevice{}, false
}

var errGone = errors.New("the browser's subscription has ended; turn push on again on that device")

func (s *Service) send(ctx context.Context, relay Relay, d trust.PushDevice) error {
	if !validEndpoint(d.Sub.Endpoint) {
		return errors.New("the device's push address is not a known push service")
	}
	gone, err := relay.Push(ctx, d.Sub.Endpoint)
	if err != nil || !gone {
		return err
	}
	// Only if it has not subscribed afresh in the meantime.
	for _, now := range s.devices.PushDevices() {
		if now.ID == d.ID && now.Sub.Endpoint == d.Sub.Endpoint {
			if err := s.devices.SetPush(d.ID, nil); err != nil {
				return err
			}
		}
	}
	return errGone
}

// Wait returns once nothing is being sent, retries included.
func (s *Service) Wait() { s.wg.Wait() }

// Close ends the pushes being sent and their retries, and returns once they
// have stopped.
func (s *Service) Close() {
	// Under mu, so that no notify starts a push once Wait has begun.
	s.mu.Lock()
	s.stop()
	s.mu.Unlock()
	s.wg.Wait()
}

// pushServices are the push services the browsers people use subscribe with.
// A name allows the host itself and any host under it. The relay keeps the
// same list (defaultPushServices in its push.go) and refuses anything else
// when a subscription reaches it; checking here as well means a paired device
// cannot get an arbitrary URL stored or forwarded by this host.
var pushServices = []string{
	"fcm.googleapis.com",        // Chrome, and the browsers built on it
	"android.googleapis.com",    // Chrome's older endpoints
	"push.services.mozilla.com", // Firefox: updates.push.services.mozilla.com
	"push.apple.com",            // Safari, and every browser on iOS: web.push.apple.com
	"notify.windows.com",        // Edge: <region>.notify.windows.com
}

func validEndpoint(e string) bool {
	if len(e) > maxEndpoint || strings.ContainsFunc(e, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
		return false
	}
	u, err := url.Parse(e)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil {
		return false
	}
	// The services answer on 443. A bare "host:" is refused too.
	if port := u.Port(); port != "" && port != "443" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, name := range pushServices {
		if host == name || strings.HasSuffix(host, "."+name) {
			return true
		}
	}
	return false
}

func (s *Service) currentRelay() Relay {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.relay
}

// device is the paired device calling, for what only one can do.
func device(ctx context.Context) (string, error) {
	id, err := trust.Caller(ctx)
	if err != nil {
		return "", err
	}
	if id == trust.Shell {
		return "", api.Errorf(proto.CodeForbidden, "only a paired device takes push notifications")
	}
	return id, nil
}

// target is the device a call may act on: itself, or any for an Owner or the
// machine itself.
func (s *Service) target(ctx context.Context, id string) (trust.PushDevice, error) {
	by, err := trust.Caller(ctx)
	if err != nil {
		return trust.PushDevice{}, err
	}
	if by != trust.Shell && by != id && !s.devices.IsOwner(by) {
		return trust.PushDevice{}, api.Errorf(proto.CodeForbidden, "a watch-only device can only change its own notifications")
	}
	for _, d := range s.devices.PushDevices() {
		if d.ID == id {
			return d, nil
		}
	}
	return trust.PushDevice{}, api.Errorf(proto.CodeNotFound, "that device has not turned on push notifications")
}

// Register adds the push methods to srv.
func Register(srv *api.Server, s *Service) {
	srv.Handle("push.status", api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.PushStatus, error) {
		res := proto.PushStatus{Devices: []proto.PushDevice{}}
		by, err := trust.Caller(ctx)
		if err != nil {
			return res, err
		}
		if by != trust.Shell {
			res.Self = by
		}
		if r := s.currentRelay(); r != nil {
			// With remote access off or the relay away there is no key. Only
			// the second is an error, and is logged.
			if res.Key, err = r.PushKey(ctx); err != nil {
				s.log.Printf("push: %v", err)
			}
		}
		for _, d := range s.devices.PushDevices() {
			res.Devices = append(res.Devices, proto.PushDevice{ID: d.ID, Name: d.Name, Kinds: d.Sub.Kinds.Said()})
		}
		return res, nil
	}))
	srv.Handle("push.subscribe", api.Func(func(ctx context.Context, _ *api.Conn, p proto.PushSubscribeParams) (proto.Empty, error) {
		id, err := device(ctx)
		if err != nil {
			return proto.Empty{}, err
		}
		if !validEndpoint(p.Endpoint) {
			return proto.Empty{}, api.Errorf(proto.CodeInvalid, "that is not a push endpoint")
		}
		return proto.Empty{}, s.devices.SetPush(id, &trust.PushSub{Endpoint: p.Endpoint, Kinds: p.Kinds})
	}))
	srv.Handle("push.showing", api.Func(func(ctx context.Context, c *api.Conn, p proto.PushShowingParams) (proto.Empty, error) {
		// The machine's own windows count too: whoever looks has seen it.
		id, err := trust.Caller(ctx)
		if err != nil {
			return proto.Empty{}, err
		}
		s.show(c, viewer{device: id, everyone: c.Role() == proto.RoleOwner, sessions: p.Sessions, focused: p.Focused})
		return proto.Empty{}, nil
	}))
	srv.Handle("push.unsubscribe", api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.Empty, error) {
		id, err := device(ctx)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, s.devices.SetPush(id, nil)
	}))
	srv.Handle("push.set", api.Func(func(ctx context.Context, _ *api.Conn, p proto.PushSetParams) (proto.Empty, error) {
		d, err := s.target(ctx, p.ID)
		if err != nil {
			return proto.Empty{}, err
		}
		d.Sub.Kinds = p.Kinds
		return proto.Empty{}, s.devices.SetPush(d.ID, &d.Sub)
	}))
	srv.Handle("push.test", api.Func(func(ctx context.Context, c *api.Conn, p proto.IDParams) (proto.Empty, error) {
		d, err := s.target(ctx, p.ID)
		if err != nil {
			return proto.Empty{}, err
		}
		s.mu.Lock()
		relay, now := s.relay, s.now()
		watching := c.Role() != proto.RoleOwner
		soon := now.Sub(s.tested[d.ID]) < betweenTests || watching && now.Sub(s.watchTested) < betweenWatchTests
		if !soon && relay != nil {
			s.tested[d.ID] = now
			if watching {
				s.watchTested = now
			}
		}
		s.mu.Unlock()
		switch {
		case relay == nil:
			return proto.Empty{}, api.Errorf(proto.CodeUnavailable, "remote access is off")
		case soon:
			return proto.Empty{}, api.Errorf(proto.CodeUnavailable, "a test was sent a moment ago; try again in a minute")
		}
		if err := s.send(ctx, relay, d); err != nil {
			return proto.Empty{}, api.Errorf(proto.CodeUnavailable, "%v", err)
		}
		return proto.Empty{}, nil
	}))
}
