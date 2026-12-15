package trust

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Email is who added and verified a device paired by email (section 5.7).
const Email = "email"

// Errors of pairing by email.
var (
	// ErrLocalOnly: email pairing is turned on only at this computer.
	ErrLocalOnly = errors.New("pairing by email can be turned on only at the machine itself")
	errEmailOff  = errors.New("pairing by email is off")
	// ErrOwnerAtComputer: a device paired by email becomes an Owner only at
	// this computer, once its safety code has been compared there.
	ErrOwnerAtComputer = errors.New("a device paired by email is made an Owner at the machine, after comparing its safety code")
	// ErrEmailOnInTerminal keeps turning pairing by email on out of the IDE's
	// own terminals, where a session could run it.
	ErrEmailOnInTerminal = errors.New("pairing by email is not turned on from Flockdeck's terminals. Run this in a terminal outside Flockdeck or over SSH, or turn it on in Settings")
	// ErrCodeUnchecked: the code compared is not the device's.
	ErrCodeUnchecked = errors.New("compare the device's safety code, then make it an Owner")
	// ErrConfirmAtComputer: the safety code of a device paired by email is
	// compared at this computer, where the person can see both codes.
	ErrConfirmAtComputer = errors.New("a device paired by email is confirmed at the machine, after comparing its safety code")
	errConfirmed         = errors.New("the device is confirmed already")
)

// EmailPairing reports whether this machine takes devices paired by email.
// It is on unless turned off, and off while the list cannot be read.
func (s *Store) EmailPairing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.broken == nil && !s.data.EmailPairingOff
}

// SetEmailPairing turns pairing by email on or off. On is for this computer
// (by is Shell) only; off is for this computer or an Owner device.
func (s *Store) SetEmailPairing(on bool, by string) error {
	s.mu.Lock()
	if err := s.usableLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	refused := func(why string, err error) error {
		s.mu.Unlock()
		s.audit.Repeated(Entry{DeviceID: by, Action: ActionRefused, Target: ActionEmailPairing, Outcome: why})
		return err
	}
	switch {
	case on && by != Shell:
		return refused("local_only", ErrLocalOnly)
	case by != Shell && !s.isOwnerLocked(by):
		return refused("not_owner", ErrNotAllowed)
	}
	was := s.data.EmailPairingOff
	s.data.EmailPairingOff = !on
	if was == !on {
		s.mu.Unlock()
		return nil
	}
	if err := s.saveLocked(); err != nil {
		s.data.EmailPairingOff = was
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	outcome := "off"
	if on {
		outcome = "on"
	}
	s.audit.Write(Entry{DeviceID: by, Action: ActionEmailPairing, Outcome: outcome})
	if r := s.currentRelay(); r != nil {
		r.EmailPairingChanged()
	}
	s.changed()
	return nil
}

// ServeEmailPairing runs the host's side of a flockdeck-pair/1 connection
// from a device whose key the relay stated, which c's Peer already has. With
// the setting on it adds the device, verified, as Watch, and answers as a
// link pairing does, with the route and then the verification. It owns c and
// returns once c is done with.
func (s *Store) ServeEmailPairing(ctx context.Context, c Channel) {
	defer c.Close()
	m, err := s.readEmailPairing(ctx, c)
	if err == nil && m.Listed != "" && m.Pair == nil && m.Abort == "" {
		// A device with a pin asks first. While its key is listed, there is
		// nothing to add.
		listed := s.keyListed(m.Listed)
		if send(ctx, c, map[string]any{"listed": listed}) != nil || listed {
			return
		}
		m, err = s.readEmailPairing(ctx, c)
	}
	if err != nil || m.Pair == nil || m.Pair.Secret != "" || m.Abort != "" || m.Listed != "" {
		s.audit.Repeated(Entry{DeviceID: Email, Action: ActionPair, Outcome: "bad_request"})
		return
	}
	reply, err := s.emailPair(c, m)
	if err != nil {
		reason := "device_list"
		switch {
		case errors.Is(err, errEmailOff):
			reason = "email_pairing_off"
		case errors.Is(err, ErrFull):
			// The one refusal the device can do something about.
			_ = send(ctx, c, map[string]any{"refused": map[string]string{"reason": "full"}})
		}
		s.audit.Repeated(Entry{DeviceID: Email, Action: ActionPair, Outcome: reason})
		return
	}
	s.changed()
	s.relayV.Lock()
	told := s.o.EmailPaired
	s.relayV.Unlock()
	if told != nil {
		told()
	}
	s.syncRoutes()
	if send(ctx, c, map[string]any{"pending": reply}) != nil {
		return
	}
	_ = send(ctx, c, map[string]any{"verified": map[string]any{"role": proto.RoleWatch}})
}

// readEmailPairing reads the device's next message, which it has
// SecretTimeout to send.
func (s *Store) readEmailPairing(ctx context.Context, c Channel) (pairRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, s.o.SecretTimeout)
	defer cancel()
	return readPairing(ctx, c)
}

// keyListed reports whether a device with the key of fingerprint, as a
// device sends it, is listed.
func (s *Store) keyListed(fingerprint string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.data.Devices, func(d *device) bool {
		fp := d.keys().Fingerprint()
		return b64.EncodeToString(fp[:]) == fingerprint
	})
}

// emailPair stores the device of c, under the lock, if the setting is on.
func (s *Store) emailPair(c Channel, m pairRequest) (pendingReply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.usableLocked(); err != nil {
		return pendingReply{}, err
	}
	if s.data.EmailPairingOff {
		return pendingReply{}, errEmailOff
	}
	peer := c.Peer()
	for _, d := range s.data.Devices {
		if bytes.Equal(d.MLDSA, peer.MLDSA) {
			return pendingReply{}, errors.New("the key is already listed")
		}
	}
	if len(s.data.Devices) >= maxDevices {
		return pendingReply{}, ErrFull
	}
	key := m.Pair.Passkey
	if key != nil && (len(key.ID) > maxPasskey || len(key.PublicKey) > maxPasskey) {
		return pendingReply{}, errors.New("the passkey is too long")
	}
	token, now := random(32), s.now().UTC()
	d := &device{
		ID: id.New(8), Name: s.uniqueNameLocked(CleanName(m.Pair.Name), ""), Role: proto.RoleWatch,
		MLDSA: bytes.Clone(peer.MLDSA), Ed25519: bytes.Clone(peer.Ed25519), Passkey: key,
		AddedAt: now, AddedBy: Email, VerifiedAt: now, VerifiedBy: Email,
		RouteID: b64.EncodeToString(random(16)), RouteHash: hashOf(token),
	}
	notices := slices.Clone(s.data.Notices)
	s.data.Devices = append(s.data.Devices, d)
	s.noticeLocked(NoticeEmail, d, Email)
	if err := s.saveLocked(); err != nil {
		s.data.Devices = s.data.Devices[:len(s.data.Devices)-1]
		s.data.Notices = notices
		return pendingReply{}, err
	}
	fp := d.keys().Fingerprint()
	s.audit.Write(Entry{DeviceID: Email, Action: ActionPair, Target: fmt.Sprintf("%s (key %x)", d.Name, fp[:8]), Outcome: OutcomeOK})
	return pendingReply{RouteID: d.RouteID, RouteToken: b64.EncodeToString(token), Machine: s.o.Machine}, nil
}

// Confirm records that the person at this computer (by is Shell) compared
// the safety code of a device paired by email, whose fingerprint is the one
// listed with that code. The device keeps its role and is no longer listed
// as added by email.
func (s *Store) Confirm(id, by, fingerprint string) error {
	s.mu.Lock()
	err := s.usableLocked()
	d := s.findLocked(id)
	switch {
	case err != nil:
	case by != Shell:
		err = ErrConfirmAtComputer
	case d == nil || !d.verified():
		err = ErrNoDevice
	case d.codeChecked():
		err = errConfirmed
	case fingerprint != s.infoLocked(d).Fingerprint:
		err = ErrCodeUnchecked
	}
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, errConfirmed) {
			return nil
		}
		return err
	}
	d.CodeCheckedAt = s.now().UTC()
	if err := s.saveLocked(); err != nil {
		d.CodeCheckedAt = time.Time{}
		s.mu.Unlock()
		return err
	}
	name := d.Name
	s.mu.Unlock()
	s.audit.Write(Entry{DeviceID: by, Action: ActionConfirm, Target: name, Outcome: OutcomeOK})
	s.changed()
	return nil
}
