package trust

import (
	"context"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func (s *Store) isOwnerLocked(id string) bool {
	d := s.findLocked(id)
	return d != nil && d.verified() && d.Role == proto.RoleOwner
}

// cancelFromLocked ends the open link and the pending devices that match.
func (s *Store) cancelFromLocked(linkBy func(string) bool) (closing []Channel, cancelled bool) {
	if s.link != nil && linkBy(s.link.by) {
		closing = s.cancelLinkLocked()
		cancelled = true
	}
	for _, d := range s.pendingLocked() {
		if linkBy(d.AddedBy) {
			closing = append(closing, s.removeLocked(d)...)
			cancelled = true
		}
	}
	return closing, cancelled
}

// SetRole changes a verified device's role and closes its connections, so the
// next one carries the new role (section 6.3). A device paired by email whose
// code nobody has compared is made an Owner only by the shell, with
// fingerprint the one listed with the code compared (section 5.7).
func (s *Store) SetRole(id string, role proto.Role, by, fingerprint string) error {
	if role != proto.RoleOwner && role != proto.RoleWatch {
		return ErrNotAllowed
	}
	s.mu.Lock()
	err := s.usableLocked()
	d := s.findLocked(id)
	switch {
	case err != nil:
	case by != Shell && !s.isOwnerLocked(by):
		err = ErrNotAllowed
	case d == nil || !d.verified():
		err = ErrNoDevice
	case role != proto.RoleOwner || d.codeChecked():
	case by != Shell:
		err = ErrOwnerAtComputer
	case fingerprint != s.infoLocked(d).Fingerprint:
		err = ErrCodeUnchecked
	}
	if err != nil || d.Role == role {
		s.mu.Unlock()
		return err
	}
	old, raisedAt, checkedAt, notices := d.Role, d.RoleRaisedAt, d.CodeCheckedAt, slices.Clone(s.data.Notices)
	d.Role = role
	if role == proto.RoleOwner {
		d.RoleRaisedAt = s.now().UTC()
		if !d.codeChecked() {
			d.CodeCheckedAt = d.RoleRaisedAt
		}
		s.noticeLocked(NoticeRole, d, by)
	}
	s.dropLocked(id)
	var closing []Channel
	cancelled := false
	if role == proto.RoleWatch {
		closing, cancelled = s.cancelFromLocked(func(maker string) bool { return maker == id })
	}
	err = s.saveLocked()
	if err != nil && role == proto.RoleOwner {
		// A raise that would not last is not made. A lowering stays. The
		// notices go back as they were: the raise's own may have pushed out
		// the oldest.
		d.Role, d.RoleRaisedAt, d.CodeCheckedAt = old, raisedAt, checkedAt
		s.data.Notices = notices
	}
	name := d.Name
	s.mu.Unlock()
	closeAll(closing)
	if cancelled {
		s.closeRendezvous()
		s.syncRoutes()
	}
	if err != nil {
		return err
	}
	s.audit.Write(Entry{DeviceID: by, Action: ActionRole, Target: name, Outcome: string(role)})
	s.changed()
	return nil
}

// Revoked is what a revoke did.
type Revoked struct {
	Removed []Info `json:"removed"` // the target first, then what it added or verified
	// Others are those added, verified or raised since the target was first
	// seen, by anyone. They are still listed; the caller offers to remove them.
	Others []Info `json:"others,omitempty"`
}

// RevokeWarning is what a revoke cannot undo.
const RevokeWarning = "Sessions and processes it started keep running, and what it did is not undone."

// Revoke removes a device and every device it added or verified (section 6.3).
// With ErrNotSaved the removal has still happened in this host.
func (s *Store) Revoke(id, by string) (Revoked, error) {
	var res Revoked
	s.mu.Lock()
	err := s.usableLocked()
	target := s.findLocked(id)
	switch {
	case err != nil:
	case by != Shell && !s.isOwnerLocked(by):
		err = ErrNotAllowed
	case target == nil:
		err = ErrNoDevice
	}
	if err != nil {
		s.mu.Unlock()
		return res, err
	}
	since := target.FirstSeen
	gone := map[string]bool{}
	var closing []Channel
	cancelled := false
	// The target goes first, so that it cannot act while the rest is worked out.
	for queue := []*device{target}; len(queue) > 0; {
		d := queue[0]
		queue = queue[1:]
		if gone[d.ID] || s.findLocked(d.ID) != d {
			continue
		}
		gone[d.ID] = true
		res.Removed = append(res.Removed, s.infoLocked(d))
		closing = append(closing, s.removeLocked(d)...)
		if d.Role == proto.RoleOwner {
			// Whoever made the link.
			c, did := s.cancelFromLocked(func(string) bool { return true })
			closing, cancelled = append(closing, c...), cancelled || did
		} else if s.link != nil && s.link.by == d.ID {
			c := s.cancelLinkLocked()
			closing, cancelled = append(closing, c...), true
		}
		for _, x := range s.data.Devices {
			if x.AddedBy == d.ID || x.VerifiedBy == d.ID {
				queue = append(queue, x)
			}
		}
	}
	if !since.IsZero() {
		after := func(t time.Time) bool { return !t.IsZero() && !t.Before(since) }
		for _, d := range s.data.Devices {
			if after(d.AddedAt) || after(d.VerifiedAt) || after(d.RoleRaisedAt) {
				res.Others = append(res.Others, s.infoLocked(d))
			}
		}
	}
	if s.saveLocked() != nil {
		err = ErrNotSaved
	}
	s.mu.Unlock()
	closeAll(closing)
	for _, d := range res.Removed {
		outcome := OutcomeOK
		if err != nil {
			outcome = "not_saved"
		}
		s.audit.Write(Entry{DeviceID: by, Action: ActionRevoke, Target: d.Name, Outcome: outcome})
	}
	if cancelled {
		s.closeRendezvous()
	}
	s.syncRoutes()
	s.changed()
	return res, err
}

// Disconnect closes every remote connection, cancels the open link and removes
// the relay's routes, for `remote disable`. The device list is kept.
func (s *Store) Disconnect(ctx context.Context) {
	s.mu.Lock()
	for id := range s.live {
		s.dropLocked(id)
	}
	closing := s.cancelLinkLocked()
	s.mu.Unlock()
	closeAll(closing)
	r := s.currentRelay()
	if r == nil {
		return
	}
	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, relayLimit)
	defer cancel()
	if err := r.CloseRendezvous(ctx); err != nil {
		s.o.Log.Printf("trust: relay rendezvous: %v", err)
	}
	if err := r.SetRoutes(ctx, []Route{}); err != nil {
		s.o.Log.Printf("trust: relay routes: %v", err)
	}
}
