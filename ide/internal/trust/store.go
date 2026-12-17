package trust

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/diskroom"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

const (
	listFile = "devices.json"
	// Shell is who did something that was not done by a device.
	Shell = "shell"

	maxName    = 64
	maxNotices = 100
	relayLimit = 15 * time.Second

	// maxDevices is the most listed: the relay takes no larger route set.
	maxDevices = 64
	// maxPerDevice is the most connections of one device, enough to replace
	// one (4.7) in two windows.
	maxPerDevice = 4
	// maxWatchLive keeps Watch devices from taking every tunnel.
	maxWatchLive = 24
	// retrySave is how often a list that could not be saved is tried again.
	retrySave = 5 * time.Second
)

var b64 = base64.RawURLEncoding

// Errors of the list. Their text reaches the shell and the local API.
var (
	ErrUnreadable = errors.New("the device list cannot be read; every remote device is refused until it can")
	ErrNoDevice   = errors.New("there is no such device")
	ErrNotAllowed = errors.New("that device may not do this")
	ErrTooMany    = errors.New("too many connections are open")
	ErrFull       = fmt.Errorf("this machine has %d devices, the most it can hold; revoke one first (flockdeck remote list, then flockdeck remote revoke)", maxDevices)
	// ErrNotSaved: done in the running host, which saves it once the disk
	// takes writes, and lost if it restarts before then.
	ErrNotSaved = errors.New("the device list could not be saved yet. Flockdeck keeps trying, and until it saves, the revoked devices would return if Flockdeck restarted")
)

// Passkey is the WebAuthn credential a device enrolled at pairing.
type Passkey struct {
	ID        string `json:"id"`
	PublicKey string `json:"publicKey"`
}

// device is one entry of devices.json (section 6.1).
type device struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Role         proto.Role `json:"role"`
	MLDSA        []byte     `json:"mldsa"`
	Ed25519      []byte     `json:"ed25519"`
	Passkey      *Passkey   `json:"passkey,omitempty"`
	AddedAt      time.Time  `json:"addedAt"`
	ExpiresAt    time.Time  `json:"expiresAt,omitzero"` // while pending
	VerifiedAt   time.Time  `json:"verifiedAt,omitzero"`
	FirstSeen    time.Time  `json:"firstSeen,omitzero"`
	LastSeen     time.Time  `json:"lastSeen,omitzero"`
	RoleRaisedAt time.Time  `json:"roleRaisedAt,omitzero"`
	// CodeCheckedAt is when the safety code of a device paired by email was
	// compared at the computer: confirmed as it is, or as it was made an
	// Owner. Until then it is listed as added by email.
	CodeCheckedAt time.Time `json:"codeCheckedAt,omitzero"`
	AddedBy       string    `json:"addedBy"`
	VerifiedBy    string    `json:"verifiedBy,omitempty"`
	RouteID       string    `json:"routeId"`
	RouteHash     string    `json:"routeHash"`
	Push          *PushSub  `json:"push,omitempty"` // goes with the entry on revoke
}

func (d *device) verified() bool { return !d.VerifiedAt.IsZero() }

// lapsed says whether a device waiting to be verified waited too long: past
// its link's expiry, or added at a time still to come, so the clock went back
// since and its expiry says nothing.
func (d *device) lapsed(now time.Time) bool { return !now.Before(d.ExpiresAt) || now.Before(d.AddedAt) }

// codeChecked reports whether someone at the computer has compared the
// device's safety code: as it was verified, for a device paired by link, and
// by Confirm or as it was made an Owner, for one paired by email.
func (d *device) codeChecked() bool { return d.AddedBy != Email || !d.CodeCheckedAt.IsZero() }

func (d *device) keys() secure.PublicKeys {
	return secure.PublicKeys{MLDSA: d.MLDSA, Ed25519: d.Ed25519}
}

// Notice is what section 6.5 records.
type Notice struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"` // NoticePending, NoticeVerified or NoticeRole
	DeviceID string    `json:"deviceId"`
	Device   string    `json:"device"`
	By       string    `json:"by"`
	At       time.Time `json:"at"`
	Seen     bool      `json:"seen,omitempty"` // acknowledged at the shell
}

// Kinds of notice.
const (
	NoticePending  = "pending"
	NoticeVerified = "verified"
	NoticeRole     = "role"
	NoticeEmail    = proto.DeviceNoticeEmail // a device paired by email
)

type listData struct {
	Devices []*device `json:"devices"`
	Notices []Notice  `json:"notices,omitempty"`
	// EmailPairingOff is the email pairing setting turned off. It is on
	// unless turned off.
	EmailPairingOff bool `json:"emailPairingOff,omitempty"`
}

// Route is one entry of the relay's route set (section 8.4).
type Route struct {
	ID   string `json:"routeId"`
	Hash string `json:"hash"`
}

// Relay is what the list asks of the relay. The tunnel implements it. An error
// never undoes anything here: the whole set is sent again on the next connect.
type Relay interface {
	OpenRendezvous(ctx context.Context, hash string, ttl time.Duration) error
	CloseRendezvous(ctx context.Context) error
	SetRoutes(ctx context.Context, routes []Route) error
	// EmailPairingChanged has the email pairing setting sent to the relay.
	EmailPairingChanged()
}

// Options configures a Store.
type Options struct {
	Dir     string // the state directory
	Machine string // sent to a pairing device
	Relay   Relay  // nil until SetRelay
	Log     *log.Logger
	// Changed is told after the list or the notices change.
	Changed func()
	// EmailPaired is told after a device was added by email.
	EmailPaired func()
	// LinkTTL is for tests; zero means 10 minutes.
	LinkTTL time.Duration
	// SecretTimeout is for tests; zero means 10 seconds.
	SecretTimeout time.Duration
	// Now is the clock that links, challenges and pending devices expire by.
	// Nil means time.Now.
	Now func() time.Time
	// Disk is told of audit lines and saves of the list the disk refused. It
	// may be nil.
	Disk *diskroom.Watch
	// RetryEvery is for tests; zero means 5 seconds.
	RetryEvery time.Duration
}

// Store is the host's device list, and the only writer of it. mu is the one
// lock that admission, verify, role changes and revoke take.
type Store struct {
	o     Options
	audit *Audit

	mu     sync.Mutex
	data   listData
	broken error // the list could not be read
	live   map[string]map[*liveConn]struct{}
	link   *link
	pairs  map[*pairConn]struct{}
	expiry *time.Timer
	// retry saves the list again after a save failed; unsaved says the list
	// in memory differs from the file.
	retry   *time.Timer
	unsaved bool
	closed  bool
	nonces  map[string]*challenge // grant challenges not yet used (6.4)

	// relayMu keeps a stale route set from overtaking a newer one.
	relayMu sync.Mutex
	relayV  sync.Mutex
	relay   Relay
}

type liveConn struct{ c io.Closer }

// Open reads the list. A list that is there and cannot be read or parsed is
// not an error: the store refuses every device and never writes over it.
// The caller holds host.lock.
func Open(o Options) *Store {
	if o.Log == nil {
		o.Log = log.New(io.Discard, "", 0)
	}
	if o.LinkTTL == 0 {
		o.LinkTTL = linkTTL
	}
	if o.SecretTimeout == 0 {
		o.SecretTimeout = secretTimeout
	}
	if o.RetryEvery == 0 {
		o.RetryEvery = retrySave
	}
	s := &Store{
		o: o, relay: o.Relay,
		audit:  OpenAudit(o.Dir, o.Log, o.Disk),
		live:   map[string]map[*liveConn]struct{}{},
		pairs:  map[*pairConn]struct{}{},
		nonces: map[string]*challenge{},
	}
	if _, err := statefile.Load(filepath.Join(o.Dir, listFile), &s.data); err != nil {
		s.broken = err
	} else if slices.Contains(s.data.Devices, nil) {
		s.broken = errors.New("an empty entry")
	}
	if s.broken != nil {
		s.data = listData{}
		o.Log.Printf("trust: %s: %v", listFile, s.broken)
		return s
	}
	s.mu.Lock()
	s.expireLocked()
	s.mu.Unlock()
	return s
}

// Close stops the timers, makes a last try at saving a list that could not be
// saved, and flushes the audit log.
func (s *Store) Close() {
	s.mu.Lock()
	if s.unsaved {
		_ = s.saveLocked()
	}
	s.closed = true
	if s.expiry != nil {
		s.expiry.Stop()
	}
	if s.retry != nil {
		s.retry.Stop()
	}
	s.mu.Unlock()
	s.audit.Close()
}

// Audit is the store's log.
func (s *Store) Audit() *Audit { return s.audit }

// Err says whether the list could be read.
func (s *Store) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usableLocked()
}

func (s *Store) usableLocked() error {
	if s.broken != nil {
		return ErrUnreadable
	}
	return nil
}

// SetRelay sets or, with nil, clears the relay.
func (s *Store) SetRelay(r Relay) {
	s.relayV.Lock()
	s.relay = r
	s.relayV.Unlock()
}

func (s *Store) currentRelay() Relay {
	s.relayV.Lock()
	defer s.relayV.Unlock()
	return s.relay
}

// saveLocked writes the list. After a failure it tries again every
// RetryEvery until a save works, so that a change made meanwhile, a revoke
// above all, does not come undone at the next restart. Only the first failure
// of a run is logged.
func (s *Store) saveLocked() error {
	if s.broken != nil {
		return ErrUnreadable
	}
	err := statefile.Save(filepath.Join(s.o.Dir, listFile), s.data)
	if err == nil {
		if s.unsaved {
			s.unsaved = false
			s.o.Disk.Wrote()
		}
		return nil
	}
	if !s.o.Disk.Refused("the device list", err) && !s.unsaved {
		s.o.Log.Printf("trust: writing %s: %v", listFile, err)
	}
	s.unsaved = true
	if s.retry == nil && !s.closed {
		s.retry = time.AfterFunc(s.o.RetryEvery, s.saveAgain)
	}
	return err
}

// saveAgain is the retry of a failed save.
func (s *Store) saveAgain() {
	defer guard.Recover("saving the device list again")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retry = nil
	if s.unsaved && !s.closed {
		_ = s.saveLocked()
	}
}

// now reads the store's clock, by the clock alone. A time.Now keeps a
// reading of the monotonic clock, which on Linux and macOS stops while the
// computer sleeps, and Go compares by it when both times have one: a link
// opened before a night's sleep was still open on waking, and a reconnect
// to the relay opened its rendezvous there again for the minutes it had
// left. What the store hands out expires when the clock says.
func (s *Store) now() time.Time {
	if s.o.Now != nil {
		return s.o.Now().Round(0)
	}
	return time.Now().Round(0)
}

// OnChange sets who is told after the list or the notices change.
func (s *Store) OnChange(f func()) {
	s.relayV.Lock()
	s.o.Changed = f
	s.relayV.Unlock()
}

// OnEmailPaired sets what is told after a device is added by email.
func (s *Store) OnEmailPaired(f func()) {
	s.relayV.Lock()
	s.o.EmailPaired = f
	s.relayV.Unlock()
}

func (s *Store) changed() {
	s.relayV.Lock()
	f := s.o.Changed
	s.relayV.Unlock()
	if f != nil {
		f()
	}
}

// Routes is the whole route set: what the tunnel sends after each connect.
func (s *Store) Routes() []Route {
	s.mu.Lock()
	defer s.mu.Unlock()
	routes := []Route{}
	for _, d := range s.data.Devices {
		if d.RouteID != "" {
			routes = append(routes, Route{ID: d.RouteID, Hash: d.RouteHash})
		}
	}
	return routes
}

// syncRoutes tells the relay the set as it is now.
func (s *Store) syncRoutes() {
	r := s.currentRelay()
	if r == nil {
		return
	}
	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), relayLimit)
	defer cancel()
	if err := r.SetRoutes(ctx, s.Routes()); err != nil {
		s.o.Log.Printf("trust: relay routes: %v", err)
	}
}

func (s *Store) findLocked(id string) *device {
	for _, d := range s.data.Devices {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (s *Store) byKeyLocked(mldsa []byte) *device {
	for _, d := range s.data.Devices {
		if bytes.Equal(d.MLDSA, mldsa) {
			if !d.verified() && d.lapsed(s.now()) {
				return nil
			}
			return d
		}
	}
	return nil
}

// Known is secure.Devices. It runs before the peer has proved anything and
// changes nothing.
func (s *Store) Known(mldsaPublic []byte) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.byKeyLocked(mldsaPublic)
	if d == nil {
		return nil, false
	}
	return bytes.Clone(d.Ed25519), true
}

// Admit is secure.Devices (section 6.2). conn's Close must not call back into
// the store: a revoke calls it under the lock.
func (s *Store) Admit(peer secure.PublicKeys, conn io.Closer) (secure.Admission, error) {
	s.mu.Lock()
	d := s.byKeyLocked(peer.MLDSA)
	if d == nil || !d.keys().Equal(peer) {
		s.mu.Unlock()
		return secure.Admission{}, ErrNoDevice
	}
	if !d.verified() {
		s.mu.Unlock()
		return secure.Admission{}, nil
	}
	if d.Role != proto.RoleOwner && d.Role != proto.RoleWatch {
		s.mu.Unlock()
		return secure.Admission{}, ErrNotAllowed
	}
	if len(s.live[d.ID]) >= maxPerDevice || d.Role == proto.RoleWatch && s.watchingLocked() >= maxWatchLive {
		s.mu.Unlock()
		return secure.Admission{}, ErrTooMany
	}
	lc := &liveConn{conn}
	if s.live[d.ID] == nil {
		s.live[d.ID] = map[*liveConn]struct{}{}
	}
	s.live[d.ID][lc] = struct{}{}
	now := s.now().UTC()
	if d.FirstSeen.IsZero() {
		d.FirstSeen = now
	}
	d.LastSeen = now
	_ = s.saveLocked() // logged; a time lost is no reason to refuse
	id, name, role := d.ID, d.Name, d.Role
	s.mu.Unlock()

	s.audit.Repeated(Entry{DeviceID: id, Action: ActionConnect, Target: name, Outcome: OutcomeOK})
	s.changed()
	return secure.Admission{Verified: true, Role: role, Release: func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.live[id], lc)
		if len(s.live[id]) == 0 {
			delete(s.live, id)
		}
	}}, nil
}

// watchingLocked counts the live connections of Watch devices.
func (s *Store) watchingLocked() (n int) {
	for id, conns := range s.live {
		if d := s.findLocked(id); d != nil && d.Role == proto.RoleWatch {
			n += len(conns)
		}
	}
	return n
}

// dropLocked closes a device's connections.
func (s *Store) dropLocked(id string) {
	for lc := range s.live[id] {
		lc.c.Close()
	}
	delete(s.live, id)
}

// Refused records a tunnel the host would not accept. err is what
// secure.Host.Accept returned.
func (s *Store) Refused(err error) {
	e := Entry{Action: ActionRefused, Outcome: "error"}
	var r *secure.Refusal
	switch {
	case errors.Is(err, secure.ErrPending):
		e.Outcome = "pending"
	case errors.As(err, &r):
		e.Outcome = string(r.Reason)
		if r.Claimed != nil {
			// Only a listed device is named. A key the list does not hold
			// costs nothing to make, so naming each would let a caller write a
			// line per key and rotate older entries out of the file.
			s.mu.Lock()
			for _, d := range s.data.Devices {
				if bytes.Equal(d.MLDSA, r.Claimed) {
					e.Target = "claimed " + d.Name
				}
			}
			s.mu.Unlock()
		}
	}
	s.audit.Repeated(e)
}

// Forbidden records a method refused for a connection's role. It fits
// api.Options.OnForbidden.
func (s *Store) Forbidden(role proto.Role, method string) {
	s.audit.Repeated(Entry{Action: ActionRefused, Target: method, Outcome: "role_" + string(role)})
}

// Info is a device as the shell and clients see it.
type Info struct {
	proto.Device
	Pending     bool      `json:"pending,omitempty"`
	AddedAt     time.Time `json:"addedAt"`
	ExpiresAt   time.Time `json:"expiresAt,omitzero"`
	VerifiedBy  string    `json:"verifiedBy,omitempty"`
	Connected   bool      `json:"connected,omitempty"`
	Fingerprint string    `json:"fingerprint"`

	code secure.PublicKeys // for the safety code
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (s *Store) infoLocked(d *device) Info {
	fp := d.keys().Fingerprint()
	return Info{
		Device: proto.Device{ID: d.ID, Name: d.Name, Role: d.Role, VerifiedAt: stamp(d.VerifiedAt),
			AddedBy: d.AddedBy, LastSeen: stamp(d.LastSeen), NeedsCode: !d.codeChecked()},
		Pending: !d.verified(), AddedAt: d.AddedAt, ExpiresAt: d.ExpiresAt, VerifiedBy: d.VerifiedBy,
		Connected: len(s.live[d.ID]) > 0, Fingerprint: b64.EncodeToString(fp[:]), code: d.keys(),
	}
}

// List is every device, oldest first.
func (s *Store) List() ([]Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.usableLocked(); err != nil {
		return nil, err
	}
	out := []Info{}
	for _, d := range s.data.Devices {
		out = append(out, s.infoLocked(d))
	}
	return out, nil
}

// Rename changes a verified or pending device's name, for the shell or an
// Owner device. The caller's role is read again under the lock, as a role
// change or revoke may have landed since its call began.
func (s *Store) Rename(id, name, by string) error {
	s.mu.Lock()
	err := s.usableLocked()
	d := s.findLocked(id)
	switch {
	case err != nil:
	case by != Shell && !s.isOwnerLocked(by):
		err = ErrNotAllowed
	case d == nil:
		err = ErrNoDevice
	}
	if err == nil {
		d.Name = s.uniqueNameLocked(CleanName(name), id)
		err = s.saveLocked()
	}
	s.mu.Unlock()
	if err == nil {
		s.changed()
	}
	return err
}

// CleanName makes a name chosen by the other side safe to print (section 5.4):
// no control, format or bidirectional characters, at most 64 characters.
func CleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || !unicode.IsGraphic(r) || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp,
			unicode.Bidi_Control, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			return -1
		}
		return r
	}, name)
	if r := []rune(strings.TrimSpace(name)); len(r) > maxName {
		name = string(r[:maxName])
	}
	if name = strings.TrimSpace(name); name == "" {
		return "Unnamed device"
	}
	return name
}

// uniqueNameLocked gives a duplicate a numbered suffix.
func (s *Store) uniqueNameLocked(name, self string) string {
	taken := func(n string) bool {
		return slices.ContainsFunc(s.data.Devices, func(d *device) bool { return d.ID != self && strings.EqualFold(d.Name, n) })
	}
	for out, i := name, 2; ; i++ {
		if !taken(out) {
			return out
		}
		suffix := fmt.Sprintf(" %d", i)
		r := []rune(name)
		out = string(r[:min(len(r), maxName-len(suffix))]) + suffix
	}
}

func (s *Store) noticeLocked(kind string, d *device, by string) {
	s.data.Notices = append(s.data.Notices, Notice{ID: id.New(8), Kind: kind, DeviceID: d.ID, Device: d.Name, By: by, At: s.now().UTC()})
	if n := len(s.data.Notices) - maxNotices; n > 0 {
		s.data.Notices = slices.Delete(s.data.Notices, 0, n)
	}
}

// Notices are the notices kept, oldest first. Each client remembers what its
// user has dismissed. A notice that a device is waiting to be verified is left
// out once it no longer waits: it was verified, refused, revoked or expired,
// and the notice would ask for something already settled.
func (s *Store) Notices() []Notice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Notice, 0, len(s.data.Notices))
	for _, n := range s.data.Notices {
		if n.Kind == NoticePending {
			if d := s.findLocked(n.DeviceID); d == nil || d.verified() {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

// SeeNotices acknowledges at the shell the notices with these ids.
func (s *Store) SeeNotices(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.usableLocked(); err != nil {
		return err
	}
	for i := range s.data.Notices {
		if slices.Contains(ids, s.data.Notices[i].ID) {
			s.data.Notices[i].Seen = true
		}
	}
	return s.saveLocked()
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b) // never fails
	return b
}

func hashOf(secret []byte) string {
	sum := sha512.Sum384(secret)
	return b64.EncodeToString(sum[:])
}
