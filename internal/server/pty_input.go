package server

import (
	"bytes"
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

// ptyKeyState is what a terminal socket knows about its device's key.
type ptyKeyState int

const (
	// ptyKeyUnchecked: the relay's roster could not give the key, now or when
	// last asked. Not a verdict on the device; typing is held back and the
	// next keystroke asks again.
	ptyKeyUnchecked ptyKeyState = iota
	// ptyKeyUnverified: the key is known and the desk has not marked it verified.
	ptyKeyUnverified
	// ptyKeyVerified: the key is known, the desk has marked exactly it verified.
	ptyKeyVerified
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
// The key is bound once, and every later answer is about that key: the one
// the socket opened with (or the first one read, if the relay could not be
// asked then), which the end-to-end handshake must also have used. Whether
// that key is marked verified is asked each time. A roster that later lists
// another key under the same id means the device was paired again; the socket
// was made with the old key, so it is closed (see look).
type ptyInput struct {
	s      *Server
	device string
	origin remote.KeyOrigin

	mu    sync.Mutex
	key   []byte    // the bound key, nil until one has been read
	stale bool      // the latest lookup could not say
	tried time.Time // the latest lookup made on a keystroke's account
	dead  bool      // the device was paired again; the socket is closing
}

func (s *Server) newPtyInput(ctx context.Context, device string, origin remote.KeyOrigin) *ptyInput {
	in := &ptyInput{s: s, device: device, origin: origin}
	in.look(ctx)
	return in
}

// state is the key's state now. It asks nothing of the relay.
func (in *ptyInput) state() ptyKeyState {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.dead || in.stale || len(in.key) == 0 {
		return ptyKeyUnchecked
	}
	v := in.s.deviceVerifier()
	if v != nil && v.DeviceVerifyState(in.device, in.origin, in.key) == remote.Verified {
		return ptyKeyVerified
	}
	return ptyKeyUnverified
}

// look asks the relay's roster for the device's key. It reports true when the
// roster lists another key than the bound one.
func (in *ptyInput) look(ctx context.Context) (rekeyed bool) {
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
	case len(in.key) == 0:
		in.key, in.stale = append([]byte(nil), cur...), false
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
	need := (in.stale || len(in.key) == 0) && !in.dead && time.Since(in.tried) >= ptyRetryEvery
	if need {
		in.tried = time.Now()
	}
	in.mu.Unlock()
	if need {
		if in.look(ctx) {
			in.s.sockets.cut(in.device)
		}
	}
}

// afterHandshake is the look made once the handshake is done. The handshake
// read the roster for itself, so it is that key which must be the one checked:
// true says the roster now lists another, and the socket is to be closed.
func (in *ptyInput) afterHandshake(ctx context.Context) (rekeyed bool) {
	return in.look(ctx)
}

// recheck is how often an open terminal socket is looked at again.
func (s *Server) ptyRecheckEvery() time.Duration {
	if s.ptyRecheck > 0 {
		return s.ptyRecheck
	}
	return ptyRecheckDefault
}

// watchPtyInput looks at an open socket again every so often: against the
// roster, so a device paired again under the same id ends it, and against the
// desk's verified mark, so the window is told when it starts or stops being
// able to type. A window that asked (notes is not nil) is sent the change as a
// frame; the one goroutine that writes the socket sends it.
func (s *Server) watchPtyInput(ctx context.Context, conn *websocket.Conn, cancel context.CancelFunc, in *ptyInput, access func() store.DeviceAccess, notes chan []byte, told interface {
	Load() any
	Store(any)
}) {
	tick := time.NewTicker(s.ptyRecheckEvery())
	defer tick.Stop()
	tell := func() {
		if notes == nil {
			return
		}
		reason, message := "", ""
		if a, st := access(), in.state(); a.EffectiveRole() != store.RoleFull || st != ptyKeyVerified {
			reason, message = ptyReadOnlyReason(a, st)
		}
		if prev, _ := told.Load().(string); prev == reason {
			return
		}
		told.Store(reason)
		frame := ptyNoteFrame(reason, message)
		select {
		case <-notes:
		default:
		}
		select {
		case notes <- frame:
		default:
		}
	}
	tell()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if in.look(ctx) {
			_ = conn.Close(websocket.StatusPolicyViolation, ptyKeyChanged)
			cancel()
			return
		}
		tell()
	}
}
