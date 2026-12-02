package server

import (
	"bytes"
	"context"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

// ptyKeyState is what a terminal socket knows about its device's key.
type ptyKeyState int

const (
	// ptyKeyUnchecked: the relay's roster could not give the key when last
	// asked. Not a verdict on the device; typing is held back and the
	// next keystroke asks again.
	ptyKeyUnchecked ptyKeyState = iota
	// ptyKeyUnverified: the key is known and the desk has not marked it verified.
	ptyKeyUnverified
	// ptyKeyVerified: the key is known, the desk has marked exactly it verified.
	ptyKeyVerified
	// ptyKeyPlaintext: the socket made no end-to-end handshake, so nothing
	// shows that whoever is on it holds any key. It never types.
	ptyKeyPlaintext
)

const (
	// ptyRetryEvery is the least time between two lookups made because a
	// keystroke arrived while the key was unchecked.
	ptyRetryEvery = 2 * time.Second
	// ptyLookBound bounds one roster lookup made for a socket.
	ptyLookBound = 3 * time.Second
	// ptyRecheckDefault is how often an open terminal socket is looked at again
	// against the roster, and its verified mark read again to see if what the
	// window may do has changed.
	ptyRecheckDefault = 5 * time.Second
)

// ptyInput is a relay terminal socket's view of whether its device may type.
//
// What may type is decided by two things only: the key the end-to-end
// handshake was made with (bind), and the desk's verified record for exactly
// that key, read each time. The relay's roster is looked at again only to take
// typing away: it never supplies the key. A relay can leave a key out of the
// roster and put it back, or list one whose private half it does not hold, and
// neither lets a socket type that did not prove it holds a verified key. A
// socket with no handshake stays as it is for its whole life.
type ptyInput struct {
	s      *Server
	device string
	origin remote.KeyOrigin
	// onRekey closes the socket, saying why.
	onRekey func()

	mu    sync.Mutex
	key   []byte    // the handshake's device key, nil on a plaintext socket
	stale bool      // the latest lookup could not say
	tried time.Time // the latest lookup made on a keystroke's account
	dead  bool      // the device was paired again; the socket is closing
}

// bind records the key the handshake used, and looks at the roster once for
// it. True says the roster lists another, and the socket is to be closed.
func (in *ptyInput) bind(ctx context.Context, key []byte) (rekeyed bool) {
	in.mu.Lock()
	in.key = append([]byte(nil), key...)
	in.stale = true // until the roster has agreed
	in.mu.Unlock()
	return in.look(ctx)
}

// state is the key's state now. It asks nothing of the relay.
func (in *ptyInput) state() ptyKeyState {
	in.mu.Lock()
	defer in.mu.Unlock()
	if len(in.key) == 0 {
		return ptyKeyPlaintext
	}
	if in.dead || in.stale {
		return ptyKeyUnchecked
	}
	v := in.s.deviceVerifier()
	if v != nil && v.DeviceVerifyState(in.device, in.origin, in.key) == remote.Verified {
		return ptyKeyVerified
	}
	return ptyKeyUnverified
}

// mayType reports whether the desk lets this device type here now.
func (in *ptyInput) mayType(a store.DeviceAccess) bool {
	return a.EffectiveRole() == store.RoleFull && in.state() == ptyKeyVerified
}

// verdict is why the window may not type, in the words it is told; both empty
// when it may.
func (in *ptyInput) verdict(a store.DeviceAccess) (reason, message string) {
	if in.mayType(a) {
		return "", ""
	}
	return ptyReadOnlyReason(a, in.state())
}

// look asks the relay's roster whether it still lists the handshake's key. It
// reports true when the roster lists another.
func (in *ptyInput) look(ctx context.Context) (rekeyed bool) {
	in.mu.Lock()
	bound := len(in.key) != 0
	in.mu.Unlock()
	if !bound {
		return false
	}
	lctx, cancel := context.WithTimeout(ctx, ptyLookBound)
	cur, ok := in.s.deviceKey(lctx, in.device, in.origin)
	cancel()
	in.mu.Lock()
	defer in.mu.Unlock()
	switch {
	case ctx.Err() != nil:
		return false
	case !ok || len(cur) == 0:
		in.stale = true
	case bytes.Equal(in.key, cur):
		in.stale = false
	default:
		in.dead = true
		return true
	}
	return false
}

// retry asks again when a keystroke arrives while the key is unchecked, which
// is how a lookup that failed once is not held against the device for the
// socket's life. At most one lookup in ptyRetryEvery.
func (in *ptyInput) retry(ctx context.Context) {
	in.mu.Lock()
	need := len(in.key) != 0 && in.stale && !in.dead && time.Since(in.tried) >= ptyRetryEvery
	if need {
		in.tried = time.Now()
	}
	in.mu.Unlock()
	if need && in.look(ctx) {
		in.onRekey()
		in.s.sockets.cut(in.device)
	}
}

// recheck is how often an open terminal socket is looked at again.
func (s *Server) ptyRecheckEvery() time.Duration {
	if s.ptyRecheck > 0 {
		return s.ptyRecheck
	}
	return ptyRecheckDefault
}

// watchPtyInput looks at an open socket again every so often against the
// roster, so a device paired again under the same id ends it, and wakes the
// writer to see whether what the window may do has changed. notes is nil for a
// window that did not ask to be told.
func (s *Server) watchPtyInput(ctx context.Context, in *ptyInput, notes chan<- struct{}) {
	tick := time.NewTicker(s.ptyRecheckEvery())
	defer tick.Stop()
	wake := func() {
		select {
		case notes <- struct{}{}:
		default:
		}
	}
	wake()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if in.look(ctx) {
			in.onRekey()
			return
		}
		wake()
	}
}

// ptyNotes is how the one goroutine that writes a terminal socket is asked to
// tell its window whether it may type. The frame is made when it is written,
// not when the change was seen, so it cannot arrive after a header that
// already says something newer.
type ptyNotes struct {
	wake <-chan struct{}
	// frame is what to send now, nil when the window already knows.
	frame func() []byte
}
