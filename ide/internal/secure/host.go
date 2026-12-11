//go:build !js

package secure

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Devices is the host's device list (section 6).
type Devices interface {
	// Known returns the Ed25519 key listed with an ML-DSA key. It is called
	// before the peer has proved anything, so it must change nothing.
	Known(mldsaPublic []byte) (ed25519Public []byte, ok bool)
	// Admit is called once both signatures are verified. Under the lock that
	// revoke takes, it reads the entry again, which must still have these
	// keys, adds conn to the live set and records the device as seen (section
	// 6.2). A revoke closes conn.
	Admit(peer PublicKeys, conn io.Closer) (Admission, error)
}

// Admission is the list's answer for a device it still holds.
type Admission struct {
	Verified bool
	Role     proto.Role
	Release  func() // takes conn out of the live set; may be nil
}

// Limits of section 4.6.
const (
	bindTimeout = 10 * time.Second
	maxWaiting  = 8
	maxPairing  = 2
	// statedWindow is how long a pairing by email has, from the tunnel's
	// open, to finish: the device sends its pairing message at once.
	statedWindow = 2 * time.Minute
)

// Host accepts tunnels. Identity and Devices are required. One Host serves
// every tunnel, since it counts them.
type Host struct {
	Identity *Identity
	Devices  Devices
	// Pairing reports whether a link is open and when it expires. Nil means
	// never.
	Pairing func() (expires time.Time, open bool)
	Timing  Timing
	// BindTimeout is for tests; zero means 10 seconds.
	BindTimeout time.Duration

	once    sync.Once
	waiting chan struct{}
	pairing chan struct{}
}

func (h *Host) init() {
	h.once.Do(func() {
		h.waiting = make(chan struct{}, maxWaiting)
		h.pairing = make(chan struct{}, maxPairing)
	})
}

func (h *Host) pairingOpen() (time.Time, bool) {
	if h.Pairing == nil {
		return time.Time{}, false
	}
	expires, open := h.Pairing()
	return expires, open && time.Now().Before(expires)
}

func take(slots chan struct{}) (release func(), ok bool) {
	select {
	case slots <- struct{}{}:
		return sync.OnceFunc(func() { <-slots }), true
	default:
		return nil, false
	}
}

type closer func() error

func (f closer) Close() error { return f() }

// Accept runs the host's side of a new tunnel, which it owns from the call on.
//
// For a verified device it sends ready and returns the flockdeck/1 connection
// and its role. For a pairing connection it returns the connection with no
// role; its Peer holds the device's keys. An unverified device is told so,
// closed and reported as ErrPending. Any other error is a *Refusal.
func (h *Host) Accept(ctx context.Context, raw net.Conn) (*Conn, proto.Role, error) {
	return h.accept(ctx, raw, nil)
}

// AcceptStated runs the host's side of a tunnel for a device pairing by
// email, whose identity fingerprint the relay stated. It takes only
// flockdeck-pair/1, and only from a device whose keys have that fingerprint,
// whether or not a link is open; a device with other keys is refused with
// ReasonStated. What the device may then do is the caller's to decide.
func (h *Host) AcceptStated(ctx context.Context, raw net.Conn, stated Fingerprint) (*Conn, error) {
	c, _, err := h.accept(ctx, raw, &stated)
	return c, err
}

func (h *Host) accept(ctx context.Context, raw net.Conn, stated *Fingerprint) (_ *Conn, _ proto.Role, err error) {
	h.init()
	release, ok := take(h.waiting)
	if !ok {
		raw.Close()
		return nil, "", refuse(ReasonBusy, nil)
	}
	// What to undo if no Conn comes of it.
	undo := []func(){release, func() { raw.Close() }}
	var claimed []byte
	defer func() {
		if err == nil {
			return
		}
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		var r *Refusal
		if errors.As(err, &r) && r.Claimed == nil {
			r.Claimed = claimed
		}
	}()

	limit := h.BindTimeout
	if limit == 0 {
		limit = bindTimeout
	}
	bindCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	stop := context.AfterFunc(bindCtx, func() { raw.Close() })
	defer stop()
	failed := func(reason Reason, err error) error {
		var r *Refusal
		switch {
		case bindCtx.Err() != nil:
			return refuse(ReasonTimeout, err)
		case errors.As(err, &r):
			return r
		}
		return refuse(reason, err)
	}

	alpns := []string{ALPN}
	if stated != nil {
		alpns = []string{ALPNPair}
	} else if _, open := h.pairingOpen(); open {
		alpns = append(alpns, ALPNPair)
	}
	var listed []byte // the Ed25519 key of the entry that was found
	ic := &idleConn{Conn: raw}
	// This may only refuse (section 4.2).
	tc := tls.Server(ic, serverConfig(h.Identity, alpns, func(cs tls.ConnectionState) error {
		key, err := checkState(cs, alpns, allowedSuites)
		if err != nil {
			return err
		}
		claimed = key
		if cs.NegotiatedProtocol == ALPNPair {
			return nil
		}
		var ok bool
		if listed, ok = h.Devices.Known(key); !ok {
			return refuse(ReasonUnknown, nil)
		}
		return nil
	}))
	if err := tc.HandshakeContext(bindCtx); err != nil {
		return nil, "", failed(ReasonHandshake, err)
	}
	s, err := newSession(tc, h.Identity, true)
	if err != nil {
		return nil, "", failed(ReasonHandshake, err)
	}

	var expires time.Time
	var pairSlot func()
	if s.alpn == ALPNPair {
		var open bool
		if stated != nil {
			expires = time.Now().Add(statedWindow)
		} else if expires, open = h.pairingOpen(); !open {
			return nil, "", refuse(ReasonNoPairing, nil)
		}
		if pairSlot, ok = take(h.pairing); !ok {
			return nil, "", refuse(ReasonBusy, nil)
		}
		undo = append(undo, pairSlot)
		// No connection outlives its link, one that stalls here included.
		t := time.AfterFunc(time.Until(expires), func() { raw.Close() })
		defer t.Stop() // an accepted Conn has its own
	}

	ed, err := s.receive(signerDevice, listed)
	if err != nil {
		return nil, "", failed(ReasonBinding, err)
	}
	peer := PublicKeys{MLDSA: claimed, Ed25519: ed}
	if stated != nil && peer.Fingerprint() != *stated {
		return nil, "", refuse(ReasonStated, nil)
	}

	var adm Admission
	if s.alpn == ALPN {
		if adm, err = h.Devices.Admit(peer, closer(raw.Close)); err != nil {
			return nil, "", failed(ReasonDevices, err)
		}
		if adm.Release != nil {
			undo = append(undo, adm.Release)
		}
		if adm.Verified && adm.Role != proto.RoleOwner && adm.Role != proto.RoleWatch {
			return nil, "", refuse(ReasonDevices, errors.New("unknown role"))
		}
	}
	if err := s.send(signerHost, h.Identity.signer); err != nil {
		return nil, "", failed(ReasonHandshake, err)
	}
	if s.alpn == ALPN {
		st := statusMsg{Status: statusPending}
		if adm.Verified {
			st = statusMsg{Status: statusReady, Role: adm.Role}
		}
		if err := writeJSON(tc, st); err != nil {
			return nil, "", failed(ReasonHandshake, err)
		}
		if !adm.Verified {
			tc.Close()
			return nil, "", ErrPending
		}
	}
	if !stop() {
		return nil, "", failed(ReasonTimeout, bindCtx.Err())
	}

	timing := h.Timing.withDefaults()
	c := newConn(ic, tc, peer, timing)
	if s.alpn == ALPNPair {
		c.after(time.Until(expires), func() { c.Close() })
		// It never reaches ready or pending, so it keeps its place in both
		// counts until it closes.
		c.whenClosed(release)
		c.whenClosed(pairSlot)
		return c, "", nil
	}
	release()
	c.mu.Lock()
	c.maxBytes = timing.MaxBytes
	c.mu.Unlock()
	c.after(timing.MaxAge, func() { c.Close() })
	if adm.Release != nil {
		c.whenClosed(adm.Release)
	}
	return c, adm.Role, nil
}
