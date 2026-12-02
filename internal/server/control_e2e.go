package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/internal/e2e"
	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

// /ws/control-e2e is the control socket of the full browser window, end-to-end
// encrypted. It carries the vocabulary of /ws/control and is served by the same
// code (serveControl); what differs is who is let in and what is on the wire.
//
//  1. Only through the relay, with Flockdeck-Remote-Origin: desk, a device id
//     and an Origin header.
//  2. The device must be full, and the key it handshakes with, the desk key,
//     must be marked verified here.
//  3. Binary frame from the window: the handshake hello (its ephemeral public
//     key). Binary frame back: the host's. Keys are derived with
//     e2e.ChannelControl, so a terminal handshake does not fit.
//  4. Every later frame, both ways, is a binary frame holding one e2e frame
//     whose plaintext is the byte e2eTagText followed by the JSON of one
//     message.
//  5. The window speaks first, with its clientHello. Nothing is served until
//     that frame has opened, which shows it holds the private key and derived
//     the keys of this channel.
//
// Any other frame closes the socket; there is no way back to plaintext on this
// route. The verification is looked at again before each message either way,
// and the relay's roster every few seconds, which can only take it away
// (ptyInput). c.remote is set and c.sealed is not, so every refusal of a relay
// window holds except those control_e2e_act.go lifts.

// capControlE2E is the cap a desk-origin window is told of in the hello of
// /ws/control. It is added there, and not for the phone or the desk.
const capControlE2E = "controlE2E"

// controlE2EPerDevice bounds how many of these sockets one device holds, the
// ones still handshaking included.
const controlE2EPerDevice = 8

// controlE2EReadLimit is /ws/control's limit on a message, and what sealing adds.
const controlE2EReadLimit = 1<<20 + 64

const controlE2ERefused = "not allowed on the encrypted control connection"

// channelResponder answers a handshake for a channel other than a terminal's.
// Remote access without it has no encrypted control socket.
type channelResponder interface {
	E2ERespondOn(ctx context.Context, ch e2e.Channel, deviceID string, origin remote.KeyOrigin, hello []byte) (*e2e.Session, []byte, error)
}

// controlE2E is one such socket's encryption and gate. conn is read by the
// socket's read loop alone and written by its writeLoop alone, as e2e.Session
// requires.
type controlE2E struct {
	in     *ptyInput
	access func() store.DeviceAccess
	conn   *e2eConn
	refuse func(reason string)

	mu sync.Mutex
	// usual is the device's usual key as the latest fresh lookup gave it, which
	// is what Control agents was granted for.
	usual []byte
	// challenges are the unused ones this socket was given, with their expiry.
	challenges map[string]time.Time
}

// gate reports whether the socket may still carry anything, and closes it when
// it may not. The roster it relies on may be old: when the relay cannot be asked,
// a key it gave before is used whatever its age (e2eRoster). A lifted command
// does not rest on that (recheck).
func (e *controlE2E) gate() bool {
	if e.in.mayType(e.access()) {
		return true
	}
	e.refuse(controlE2ERefused)
	return false
}

// read is the next message from the window.
func (e *controlE2E) read(ctx context.Context) ([]byte, error) {
	typ, data, err := e.conn.Read(ctx)
	if err == nil && typ != websocket.MessageText {
		err = errors.New("e2e: a control frame not tagged as text")
	}
	if err != nil {
		// A session that has refused a frame is not carried on.
		e.refuse("bad frame")
		return nil, err
	}
	if !e.gate() {
		return nil, errors.New(controlE2ERefused)
	}
	return data, nil
}

// write seals and sends one message.
func (e *controlE2E) write(ctx context.Context, data []byte) bool {
	return e.gate() && e.conn.Write(ctx, websocket.MessageText, data) == nil
}

// controlE2ESlots counts the sockets each device holds.
type controlE2ESlots struct {
	mu sync.Mutex
	by map[string]int
}

func (l *controlE2ESlots) take(device string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by[device] >= controlE2EPerDevice {
		return false
	}
	if l.by == nil {
		l.by = map[string]int{}
	}
	l.by[device]++
	return true
}

func (l *controlE2ESlots) release(device string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by[device]--; l.by[device] <= 0 {
		delete(l.by, device)
	}
}

// handleControlE2E serves /ws/control-e2e.
func (s *Server) handleControlE2E(w http.ResponseWriter, r *http.Request) {
	if !fromRemote(r) {
		http.NotFound(w, r)
		return
	}
	device := r.Header.Get("Flockdeck-Remote-Device")
	if r.Header.Get("Flockdeck-Remote-Origin") != "desk" || r.Header.Get("Origin") == "" || !validDeviceID(device) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// No origin patterns, as on /ws/control, and no compression: ciphertext.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(controlE2EReadLimit)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		select {
		case <-s.closed:
			cancel()
		case <-ctx.Done():
		}
	}()

	var once sync.Once
	refuse := func(reason string) {
		once.Do(func() {
			_ = conn.Close(websocket.StatusPolicyViolation, reason)
			cancel()
		})
	}
	// Listed before the device is looked at, so a change of role in between
	// ends it.
	defer s.sockets.add(device, cancel)()

	ra := s.remoteAccess()
	responder, ok := ra.(channelResponder)
	if !ok || s.deviceAccess(device).EffectiveRole() != store.RoleFull {
		refuse(controlE2ERefused)
		return
	}
	if !s.controlSlots.take(device) {
		refuse("too many connections")
		return
	}
	defer s.controlSlots.release(device)

	// One bound for everything up to the window's first frame.
	hctx, hcancel := context.WithTimeout(ctx, e2eHandshakeTimeout)
	defer hcancel()
	if !ra.E2ECapable(hctx, device, remote.KeyOriginDesk) {
		refuse(controlE2ERefused)
		return
	}
	sess, err := controlHandshake(hctx, responder, conn, device)
	if err != nil {
		refuse("end-to-end handshake failed")
		return
	}

	in := &ptyInput{s: s, device: device, origin: remote.KeyOriginDesk, onRekey: func() { refuse(ptyKeyChanged) }}
	if in.bind(hctx, sess.DeviceStaticKey()) {
		refuse(ptyKeyChanged)
		return
	}
	enc := &controlE2E{
		in:     in,
		access: func() store.DeviceAccess { return s.deviceAccess(device) },
		conn:   &e2eConn{conn: conn, sess: sess},
		refuse: refuse,
	}
	if !enc.gate() {
		return
	}
	// The window's first frame, before anything is told to it.
	first, err := enc.read(hctx)
	if err != nil {
		return
	}
	var cmd command
	if messageType(first) != "clientHello" || json.Unmarshal(first, &cmd) != nil || cmd.Cmd != "" {
		refuse("expected clientHello")
		return
	}

	go func() {
		tick := time.NewTicker(s.ptyRecheckEvery())
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if in.look(ctx) {
				refuse(ptyKeyChanged)
				return
			}
			if ctx.Err() != nil || !enc.gate() {
				return
			}
		}
	}()

	c := &controlClient{
		conn:       conn,
		out:        make(chan []byte, 64),
		ready:      make(chan struct{}, 1),
		remote:     true,
		device:     device,
		deskOrigin: true,
		page:       true,
		enc:        enc,
		accessOf:   enc.access,
	}
	s.clientFrame(c, "clientHello", first)
	s.serveControl(ctx, conn, c)
}

// controlHandshake is e2eHandshake for the control channel.
func controlHandshake(ctx context.Context, ra channelResponder, conn *websocket.Conn, device string) (*e2e.Session, error) {
	typ, hello, err := conn.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the handshake hello: %w", err)
	}
	if typ != websocket.MessageBinary {
		return nil, errors.New("the handshake hello arrived as a text frame")
	}
	sess, response, err := ra.E2ERespondOn(ctx, e2e.ChannelControl, device, remote.KeyOriginDesk, hello)
	if err != nil {
		return nil, fmt.Errorf("respond to the handshake: %w", err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, response); err != nil {
		return nil, fmt.Errorf("send the handshake response: %w", err)
	}
	return sess, nil
}
