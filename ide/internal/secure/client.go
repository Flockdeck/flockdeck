package secure

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/proto/wire"
)

type statusMsg struct {
	Status string    `json:"status"`
	Role   wire.Role `json:"role,omitempty"`
}

// role is the role a ready status grants, ErrPending for a device not yet
// verified, and an error for anything else.
func (st statusMsg) role() (wire.Role, error) {
	switch {
	case st.Status == statusPending && st.Role == "":
		return "", ErrPending
	case st.Status == statusReady && (st.Role == wire.RoleOwner || st.Role == wire.RoleWatch):
		return st.Role, nil
	}
	return "", fmt.Errorf("%w: unknown status", ErrRecord)
}

const (
	statusReady   = "ready"
	statusPending = "pending"
)

// Dial opens flockdeck/1 over a tunnel to a paired host and returns once the
// host has proved its keys and said ready. It owns raw from the call on.
func Dial(ctx context.Context, raw net.Conn, id *Identity, host PublicKeys, timing Timing) (_ *Conn, _ wire.Role, err error) {
	timing = timing.withDefaults()
	ic := &idleConn{Conn: raw}
	defer func() {
		if err != nil {
			raw.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()

	s, err := dialTLS(ctx, ic, id, ALPN, func(key []byte) bool { return bytes.Equal(key, host.MLDSA) })
	if err != nil {
		return nil, "", err
	}
	if err := s.send(signerDevice, id.signer); err != nil {
		return nil, "", deviceError(ctx, err)
	}
	if _, err := s.receive(signerHost, host.Ed25519); err != nil {
		return nil, "", deviceError(ctx, err)
	}
	var st statusMsg
	if err := readJSON(s.tc, &st); err != nil {
		return nil, "", deviceError(ctx, err)
	}
	role, err := st.role()
	if err != nil {
		return nil, "", err
	}
	if !stop() {
		return nil, "", ctx.Err()
	}
	c := newConn(ic, s.tc, host, timing)
	c.mu.Lock()
	c.dueBytes = timing.ReplaceBytes
	c.mu.Unlock()
	c.after(timing.ReplaceAge, c.askReplace)
	return c, role, nil
}

// DialPair opens flockdeck-pair/1 and checks the host against the link's
// fingerprint (section 5.2 steps 2 to 5). If they differ it returns ErrHostKey
// with nothing of the pairing sent. The caller sends the pairing messages.
func DialPair(ctx context.Context, raw net.Conn, id *Identity, link Fingerprint, timing Timing) (*Conn, error) {
	return dialPair(ctx, raw, id, timing, func(host PublicKeys) bool { return host.Fingerprint() == link })
}

// DialEmailPair opens flockdeck-pair/1 to a host the relay named for a
// pairing by email. With no link there is no fingerprint to check the host
// against: its keys are the returned Conn's Peer, which the device pins and
// shows the safety code of, for the user to compare with the host's.
func DialEmailPair(ctx context.Context, raw net.Conn, id *Identity, timing Timing) (*Conn, error) {
	return dialPair(ctx, raw, id, timing, func(PublicKeys) bool { return true })
}

func dialPair(ctx context.Context, raw net.Conn, id *Identity, timing Timing, hostOK func(PublicKeys) bool) (_ *Conn, err error) {
	timing = timing.withDefaults()
	ic := &idleConn{Conn: raw}
	defer func() {
		if err != nil {
			raw.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()

	// The host cannot be checked until its Ed25519 key arrives.
	s, err := dialTLS(ctx, ic, id, ALPNPair, func([]byte) bool { return true })
	if err != nil {
		return nil, err
	}
	if err := s.send(signerDevice, id.signer); err != nil {
		return nil, deviceError(ctx, err)
	}
	ed, err := s.receive(signerHost, nil)
	if err != nil {
		return nil, deviceError(ctx, err)
	}
	mk, err := checkState(s.tc.ConnectionState(), []string{ALPNPair}, allowedSuites)
	if err != nil {
		return nil, err
	}
	host := PublicKeys{MLDSA: mk, Ed25519: ed}
	if !hostOK(host) {
		return nil, ErrHostKey
	}
	if !stop() {
		return nil, ctx.Err()
	}
	return newConn(ic, s.tc, host, timing), nil
}

func dialTLS(ctx context.Context, raw net.Conn, id *Identity, alpn string, pinned func([]byte) bool) (*session, error) {
	// A wrong host is refused here, before this device's certificate is sent.
	tc := tls.Client(raw, clientConfig(id, alpn, func(cs tls.ConnectionState) error {
		key, err := checkState(cs, []string{alpn}, allowedSuites)
		if err != nil {
			return err
		}
		if !pinned(key) {
			return ErrHostKey
		}
		return nil
	}))
	if err := tc.HandshakeContext(ctx); err != nil {
		return nil, deviceError(ctx, err)
	}
	return newSession(tc, id, false)
}

// deviceError sorts a failure into the rows of the table in section 4.8.
func deviceError(ctx context.Context, err error) error {
	var r *Refusal
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, errBinding):
		// A signature that does not verify against the pin is another machine.
		return fmt.Errorf("%w: %w", ErrHostKey, err)
	case errors.Is(err, ErrHostKey), errors.As(err, &r), errors.Is(err, ErrRecord):
		return err
	case strings.Contains(err.Error(), "no application protocol"):
		return fmt.Errorf("%w: %w", ErrVersion, err)
	}
	return fmt.Errorf("%w: %w", ErrRefused, err)
}

// Backoff is the delay before a device retries (section 4.7). The zero value
// is ready to use.
type Backoff struct {
	next time.Duration
	// quick is how many tries are left at restartStep, after Restarting.
	quick int
	// restarted is whether the quick tries were given since a connection last
	// settled, so a relay that stays down, or that keeps closing connections
	// soon after taking them, falls back to the doubling delay.
	restarted bool
}

const (
	backoffMin = time.Second
	backoffMax = time.Minute
	// backoffSettled is how long a connection must stay ready before the delay
	// starts again from the bottom.
	backoffSettled = time.Minute
	// A relay that is restarting is back within a few seconds to a minute, so
	// for about a minute the tries come every half restartStep to one and a
	// half, spread as the other delays are.
	restartStep  = time.Second
	restartTries = 60
)

// Delay is how long to wait before the next try: between half the current
// step and all of it, so that the devices and hosts a relay restart cut off
// do not all come back in the same instant. The step starts at a second and
// grows by half each time, so a relay back after a few seconds is found soon
// after.
func (b *Backoff) Delay() time.Duration {
	if b.quick > 0 {
		b.quick--
		return restartStep/2 + rand.N(restartStep+1)
	}
	step := max(b.next, backoffMin)
	b.next = min(step*3/2, backoffMax)
	return step/2 + rand.N(step/2+1)
}

// Ended is told how long a connection stayed ready.
func (b *Backoff) Ended(readyFor time.Duration) {
	if readyFor >= backoffSettled {
		b.next, b.restarted, b.quick = 0, false, 0
	}
}

// Restarting is told that the relay said it is restarting. The next tries,
// for about a minute, come every half second to second and a half; after
// that, or once they were given since a connection last settled, Delay grows
// as before.
func (b *Backoff) Restarting() {
	if !b.restarted {
		b.restarted, b.quick = true, restartTries
	}
}
