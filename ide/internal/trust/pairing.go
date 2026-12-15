package trust

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

const (
	linkTTL    = 10 * time.Minute
	maxWrong   = 5
	maxPasskey = 1024
	// secretTimeout is how long a pairing connection has to send the secret,
	// which a client does as soon as the channel is up. A silent one would
	// otherwise keep one of the two places for as long as the link.
	secretTimeout = 10 * time.Second
)

// Errors of pairing and verifying.
var (
	ErrNoPending   = errors.New("no device is waiting to be verified")
	ErrChanged     = errors.New("the pending device is not the one that was shown; nothing was verified")
	errLinkClosed  = errors.New("the link is not open")
	errWrongSecret = errors.New("wrong secret")
)

// link is the one open pairing link (section 5.1).
type link struct {
	secret     []byte
	rendezvous string // its hash, as the relay was given it
	expires    time.Time
	by         string // Shell or the device that made it
	used       bool
	wrong      int
}

func (l *link) open(now time.Time) bool { return l != nil && !l.used && now.Before(l.expires) }

// Channel is a pairing connection. *secure.Conn is one.
type Channel interface {
	Peer() secure.PublicKeys
	Read(ctx context.Context) ([]byte, error)
	Write(ctx context.Context, msg []byte) error
	Close() error
}

var _ Channel = (*secure.Conn)(nil)
var _ secure.Devices = (*Store)(nil)
var _ io.Closer = Channel(nil)

type pairConn struct {
	c        Channel
	l        *link
	deviceID string // set once the secret was right
}

// Link is what `remote pair` shows. It is a secret: never log or store it.
type Link struct {
	URL     string    `json:"url"`
	Expires time.Time `json:"expires"`
}

// Pairing is secure.Host.Pairing: a link is open, and until when.
func (s *Store) Pairing() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.link.open(s.now()) {
		return time.Time{}, false
	}
	return s.link.expires, true
}

// Rendezvous is the open link's rendezvous hash and when it ends, for opening
// it again on a relay that restarted.
func (s *Store) Rendezvous() (hash string, expires time.Time, open bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.link.open(s.now()) {
		return "", time.Time{}, false
	}
	return s.link.rendezvous, s.link.expires, true
}

// StartPairing makes a link, cancelling the previous one and removing every
// pending device. origin is the client's, built in or set by whoever runs it,
// never taken from the relay.
func (s *Store) StartPairing(ctx context.Context, origin string, host secure.Fingerprint, by string) (Link, error) {
	r := s.currentRelay()
	if r == nil {
		return Link{}, errors.New("remote access is off")
	}
	secret, rendezvous := random(16), random(16)

	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	s.mu.Lock()
	if err := s.usableLocked(); err != nil {
		s.mu.Unlock()
		return Link{}, err
	}
	if by != Shell && !s.isOwnerLocked(by) {
		s.mu.Unlock()
		return Link{}, ErrNotAllowed
	}
	if len(s.data.Devices)-len(s.pendingLocked()) >= maxDevices {
		s.mu.Unlock()
		return Link{}, ErrFull
	}
	closing, removed := s.cancelLinkLocked(), false
	for _, d := range s.pendingLocked() {
		closing = append(closing, s.removeLocked(d)...)
		removed = true
	}
	l := &link{secret: secret, rendezvous: hashOf(rendezvous), expires: s.now().Add(s.o.LinkTTL), by: by}
	s.link = l
	var err error
	if removed {
		err = s.saveLocked()
	}
	s.mu.Unlock()
	closeAll(closing)

	if err == nil {
		rctx, cancel := context.WithTimeout(ctx, relayLimit)
		defer cancel()
		if removed {
			if rerr := r.SetRoutes(rctx, s.Routes()); rerr != nil {
				s.o.Log.Printf("trust: relay routes: %v", rerr)
			}
		}
		err = r.OpenRendezvous(rctx, l.rendezvous, s.o.LinkTTL)
	}
	if err != nil {
		s.mu.Lock()
		if s.link == l {
			s.link = nil
		}
		s.mu.Unlock()
		return Link{}, fmt.Errorf("the link could not be opened: %w", err)
	}
	s.audit.Write(Entry{DeviceID: by, Action: ActionPairLink, Outcome: OutcomeOK})
	if removed {
		s.changed()
	}
	return Link{
		URL: fmt.Sprintf("%s/pair#1.%s.%s.%s", origin,
			b64.EncodeToString(rendezvous), b64.EncodeToString(secret), b64.EncodeToString(host[:])),
		Expires: l.expires,
	}, nil
}

// cancelLinkLocked ends the link and its pairing connections, which the caller
// closes after unlocking. It removes no device.
func (s *Store) cancelLinkLocked() (closing []Channel) {
	s.link = nil
	for p := range s.pairs {
		closing = append(closing, p.c)
		delete(s.pairs, p)
	}
	return closing
}

func closeAll(cs []Channel) {
	for _, c := range cs {
		c.Close()
	}
}

// closeRendezvous tells the relay, unless a new link has been made since.
func (s *Store) closeRendezvous() {
	r := s.currentRelay()
	if r == nil {
		return
	}
	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	if _, open := s.Pairing(); open {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), relayLimit)
	defer cancel()
	if err := r.CloseRendezvous(ctx); err != nil {
		s.o.Log.Printf("trust: relay rendezvous: %v", err)
	}
}

func (s *Store) pendingLocked() []*device {
	var out []*device
	for _, d := range s.data.Devices {
		if !d.verified() {
			out = append(out, d)
		}
	}
	return out
}

// removeLocked takes a device out of the list, closes its live connections and
// returns its pairing connections for the caller to close.
func (s *Store) removeLocked(d *device) (closing []Channel) {
	for i, x := range s.data.Devices {
		if x == d {
			s.data.Devices = append(s.data.Devices[:i:i], s.data.Devices[i+1:]...)
			break
		}
	}
	s.dropLocked(d.ID)
	s.forgetChallengesLocked(d.ID)
	return s.takePairsLocked(d.ID)
}

// takePairsLocked unlists the pairing connections waiting for the device with
// id deviceID and returns them.
func (s *Store) takePairsLocked(deviceID string) (waiting []Channel) {
	for p := range s.pairs {
		if p.deviceID == deviceID {
			waiting = append(waiting, p.c)
			delete(s.pairs, p)
		}
	}
	return waiting
}

// expireLocked removes pending devices past their time (section 5.2) and sets
// the timer for the next one.
func (s *Store) expireLocked() {
	if s.closed || s.broken != nil {
		return
	}
	if s.expiry != nil {
		s.expiry.Stop()
		s.expiry = nil
	}
	var closing []Channel
	var next time.Time
	removed := false
	for _, d := range s.pendingLocked() {
		if !s.now().Before(d.ExpiresAt) {
			closing = append(closing, s.removeLocked(d)...)
			removed = true
			s.audit.Write(Entry{DeviceID: Shell, Action: ActionExpire, Target: d.Name, Outcome: OutcomeOK})
		} else if next.IsZero() || d.ExpiresAt.Before(next) {
			next = d.ExpiresAt
		}
	}
	if !next.IsZero() {
		s.expiry = time.AfterFunc(next.Sub(s.now()), func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.expireLocked()
		})
	}
	if removed {
		_ = s.saveLocked()
		go func() {
			defer guard.Recover("closing a device's connections")
			closeAll(closing)
			s.syncRoutes()
			s.changed()
		}()
	}
}

type pairRequest struct {
	Pair *struct {
		Secret  string   `json:"secret"`
		Name    string   `json:"name"`
		Passkey *Passkey `json:"passkey,omitempty"`
	} `json:"pair,omitempty"`
	Abort string `json:"abort,omitempty"`
	// Listed is, in a pairing by email only, the fingerprint of the key a
	// device with a pin for this machine pinned, asking whether it is still
	// listed (section 5.7).
	Listed string `json:"listed,omitempty"`
}

type pendingReply struct {
	RouteID    string `json:"routeId"`
	RouteToken string `json:"routeToken"`
	Machine    string `json:"machine"`
	ExpiresAt  string `json:"expiresAt"`
}

func readPairing(ctx context.Context, c Channel) (pairRequest, error) {
	var m pairRequest
	b, err := c.Read(ctx)
	if err != nil {
		return m, err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return m, err
	}
	if _, err := d.Token(); err != io.EOF {
		return m, errors.New("more than one object")
	}
	return m, nil
}

func send(ctx context.Context, c Channel, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, relayLimit)
	defer cancel()
	return c.Write(ctx, b)
}

// ServePairing runs the host's side of a flockdeck-pair/1 connection (section
// 5.2 steps 6 to 10). It owns c and returns once c is done with.
func (s *Store) ServePairing(ctx context.Context, c Channel) {
	defer c.Close()
	s.mu.Lock()
	if !s.link.open(s.now()) {
		s.mu.Unlock()
		return
	}
	p := &pairConn{c: c, l: s.link}
	s.pairs[p] = struct{}{}
	expires := s.link.expires
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pairs, p)
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithDeadline(ctx, expires)
	defer cancel()

	first, cancelFirst := context.WithTimeout(ctx, s.o.SecretTimeout)
	m, err := readPairing(first, c)
	cancelFirst()
	if err != nil || m.Pair == nil || m.Abort != "" {
		return
	}
	reply, err := s.pair(p, m)
	if err != nil {
		reason := "link_closed"
		if errors.Is(err, errWrongSecret) {
			reason = "wrong_secret"
		} else if !errors.Is(err, errLinkClosed) {
			reason = "device_list"
		}
		s.audit.Repeated(Entry{Action: ActionPair, Outcome: reason})
		return
	}
	s.changed()
	s.syncRoutes()
	if send(ctx, c, map[string]any{"pending": reply}) != nil {
		return
	}
	// The device may still say the codes do not match.
	m, err = readPairing(ctx, c)
	if err == nil && m.Pair == nil && m.Abort == "mismatch" {
		s.abort(ctx, p)
	}
}

// pair checks the secret and stores the device, in one step under the lock.
func (s *Store) pair(p *pairConn, m pairRequest) (pendingReply, error) {
	secret, err := b64.DecodeString(m.Pair.Secret)
	if err != nil {
		secret = nil
	}
	s.mu.Lock()
	if s.link != p.l || !s.link.open(s.now()) {
		s.mu.Unlock()
		return pendingReply{}, errLinkClosed
	}
	if subtle.ConstantTimeCompare(secret, p.l.secret) != 1 {
		p.l.wrong++
		var closing []Channel
		cancelled := p.l.wrong >= maxWrong
		if cancelled {
			closing = s.cancelLinkLocked()
		}
		s.mu.Unlock()
		if cancelled {
			closeAll(closing)
			s.closeRendezvous()
		}
		return pendingReply{}, errWrongSecret
	}
	// Everything from here on happens under s.mu, so the link is still
	// single-use: it is marked used below, before the lock is let go, and a
	// second connection then finds it closed. A pairing that fails after the
	// right secret leaves the link open to try again.
	defer s.mu.Unlock()
	if err := s.usableLocked(); err != nil {
		return pendingReply{}, err
	}
	peer := p.c.Peer()
	for _, d := range s.data.Devices {
		if bytes.Equal(d.MLDSA, peer.MLDSA) {
			return pendingReply{}, errors.New("the key is already listed")
		}
	}
	key := m.Pair.Passkey
	if key != nil && (len(key.ID) > maxPasskey || len(key.PublicKey) > maxPasskey) {
		return pendingReply{}, errors.New("the passkey is too long")
	}
	token := random(32)
	d := &device{
		ID: id.New(8), Name: s.uniqueNameLocked(CleanName(m.Pair.Name), ""), Role: proto.RoleWatch,
		MLDSA: bytes.Clone(peer.MLDSA), Ed25519: bytes.Clone(peer.Ed25519), Passkey: key,
		AddedAt: s.now().UTC(), ExpiresAt: p.l.expires.UTC(), AddedBy: p.l.by,
		RouteID: b64.EncodeToString(random(16)), RouteHash: hashOf(token),
	}
	notices := slices.Clone(s.data.Notices)
	s.data.Devices = append(s.data.Devices, d)
	s.noticeLocked(NoticePending, d, p.l.by)
	if err := s.saveLocked(); err != nil {
		// Neither the device nor its notice, which may have pushed out the
		// oldest one, is kept: the next save would write them.
		s.data.Devices = s.data.Devices[:len(s.data.Devices)-1]
		s.data.Notices = notices
		return pendingReply{}, err
	}
	p.l.used = true
	p.deviceID = d.ID
	s.expireLocked() // sets the timer
	s.audit.Write(Entry{DeviceID: p.l.by, Action: ActionPair, Target: d.Name, Outcome: OutcomeOK})
	return pendingReply{
		RouteID: d.RouteID, RouteToken: b64.EncodeToString(token),
		Machine: s.o.Machine, ExpiresAt: stamp(d.ExpiresAt),
	}, nil
}

// abort removes the pending device of a connection whose user says the codes
// differ. A device already verified stays (section 5.2).
func (s *Store) abort(ctx context.Context, p *pairConn) {
	s.mu.Lock()
	d := s.findLocked(p.deviceID)
	if d == nil || d.verified() {
		s.mu.Unlock()
		return
	}
	delete(s.pairs, p) // closed by its own server
	closing := s.removeLocked(d)
	_ = s.saveLocked()
	name := d.Name
	s.mu.Unlock()
	closeAll(closing)
	s.audit.Write(Entry{DeviceID: p.deviceID, Action: ActionRefused, Target: name, Outcome: "mismatch"})
	// Tells the device it was removed while still pending.
	_ = send(ctx, p.c, map[string]any{"refused": struct{}{}})
	s.syncRoutes()
	s.changed()
}

// Pending is a device waiting to be verified, with what the owner compares.
type Pending struct {
	Info
	SafetyCode [8]string `json:"safetyCode"`
}

// PendingDevices lists those waiting, with the safety code against host.
func (s *Store) PendingDevices(host secure.PublicKeys) ([]Pending, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.usableLocked(); err != nil {
		return nil, err
	}
	s.expireLocked()
	out := []Pending{}
	for _, d := range s.pendingLocked() {
		out = append(out, Pending{Info: s.infoLocked(d), SafetyCode: secure.SafetyCode(host, d.keys())})
	}
	return out, nil
}

// pendingWithLocked is the pending device listed with fingerprint. With none
// waiting it is ErrNoPending, and with others but not that one ErrChanged.
func (s *Store) pendingWithLocked(fingerprint string) (*device, error) {
	var d *device
	pending := s.pendingLocked()
	for _, x := range pending {
		if s.infoLocked(x).Fingerprint == fingerprint {
			d = x
		}
	}
	switch {
	case d != nil:
		return d, nil
	case len(pending) == 0:
		return nil, ErrNoPending
	}
	return nil, ErrChanged
}

// Verify answers for the pending device whose code was shown: fingerprint is
// the one listed with that code. With yes false the device is removed.
func (s *Store) Verify(ctx context.Context, fingerprint string, yes bool, by string) (Info, error) {
	s.mu.Lock()
	if err := s.usableLocked(); err != nil {
		s.mu.Unlock()
		return Info{}, err
	}
	if by != Shell && !s.isOwnerLocked(by) {
		s.mu.Unlock()
		return Info{}, ErrNotAllowed
	}
	s.expireLocked()
	d, err := s.pendingWithLocked(fingerprint)
	if err != nil {
		s.mu.Unlock()
		return Info{}, err
	}
	waiting := s.takePairsLocked(d.ID)
	var answer any
	info := s.infoLocked(d)
	if yes {
		until, notices := d.ExpiresAt, slices.Clone(s.data.Notices)
		d.VerifiedAt, d.VerifiedBy, d.ExpiresAt = s.now().UTC(), by, time.Time{}
		s.noticeLocked(NoticeVerified, d, by)
		if err = s.saveLocked(); err != nil {
			// noticeLocked may have dropped the oldest notice to make room.
			d.VerifiedAt, d.VerifiedBy, d.ExpiresAt = time.Time{}, "", until
			s.data.Notices = notices
		}
		info = s.infoLocked(d)
		answer = map[string]any{"verified": map[string]any{"role": d.Role}}
	} else {
		// A refusal stands even when it cannot be saved: the device is not
		// listed, and after a restart it is only waiting again, unverified.
		// The error is still returned, so the caller does not say it was done.
		s.removeLocked(d)
		err = s.saveLocked()
		answer = map[string]any{"refused": struct{}{}}
	}
	name := d.Name
	s.mu.Unlock()
	if err != nil && yes {
		closeAll(waiting)
		return Info{}, err
	}
	for _, c := range waiting {
		_ = send(ctx, c, answer)
		c.Close()
	}
	e := Entry{DeviceID: by, Action: ActionVerify, Target: name, Outcome: OutcomeOK}
	if !yes {
		e.Action, e.Outcome = ActionRefused, "verify_no"
		s.syncRoutes()
	}
	s.audit.Write(e)
	s.changed()
	if err != nil {
		return Info{}, err
	}
	return info, nil
}
