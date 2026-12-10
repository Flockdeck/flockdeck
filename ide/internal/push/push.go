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
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/internal/tunnel"
	"github.com/jmwri/flockdeck/ide/proto"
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

const (
	waiting kind = iota
	finished
	failed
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
	sent   map[string]time.Time          // by device, when a push last went
	busy   map[string]bool               // by device, a push is being sent
	tested map[string]time.Time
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
		states: map[string]proto.SessionState{}, sent: map[string]time.Time{}, busy: map[string]bool{}, tested: map[string]time.Time{}}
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
	var id string
	var state proto.SessionState
	var code *int
	switch e := data.(type) {
	case proto.Session:
		id, state, code = e.ID, e.State, e.ExitCode
	case proto.SessionExited:
		id, state, code = e.ID, proto.StateExited, &e.ExitCode
		if e.Ended {
			code = nil
		}
	default:
		return
	}
	s.mu.Lock()
	old := s.states[id]
	if event == "session.exited" {
		delete(s.states, id)
	} else {
		s.states[id] = state
	}
	s.mu.Unlock()
	if old == state {
		return
	}
	switch {
	case state == proto.StateWaiting:
		s.notify(waiting)
	case state == proto.StateFinished:
		s.notify(finished)
	case state == proto.StateExited && code != nil && *code != 0:
		s.notify(failed)
	}
}

func wants(k proto.PushKinds, what kind) bool {
	return what == waiting && k.Waiting || what == finished && k.Finished || what == failed && k.Error
}

// notify has each device that wants this kind told. A device that was told
// within the last minute, or is being told now, is not told again: the browser
// shows only the latest, and a notification has no content of its own.
func (s *Service) notify(what kind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.relay == nil || s.ctx.Err() != nil {
		return
	}
	relay, now := s.relay, s.now()
	for _, d := range s.devices.PushDevices() {
		if !wants(d.Sub.Kinds, what) || s.busy[d.ID] || now.Sub(s.sent[d.ID]) < between {
			continue
		}
		s.busy[d.ID] = true
		s.wg.Add(1)
		go s.deliver(relay, d.ID, what)
	}
}

// deliver sends one notification to a device, again with backoff while the
// relay cannot take it, and marks it sent once it went. Nothing is said while
// remote access is off, nor once the device no longer wants this kind.
func (s *Service) deliver(relay Relay, id string, what kind) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		delete(s.busy, id)
		s.mu.Unlock()
	}()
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
			s.sent[id] = s.now()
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
		return errors.New("not sending to an endpoint that is not a known push service")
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
			res.Devices = append(res.Devices, proto.PushDevice{ID: d.ID, Name: d.Name, Kinds: d.Sub.Kinds})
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
			return proto.Empty{}, api.Errorf(proto.CodeUnavailable, "a test was just sent; wait a little and try again")
		}
		if err := s.send(ctx, relay, d); err != nil {
			return proto.Empty{}, api.Errorf(proto.CodeUnavailable, "%v", err)
		}
		return proto.Empty{}, nil
	}))
}
