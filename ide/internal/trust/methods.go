package trust

import (
	"bytes"
	"context"
	"errors"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

type callerKey struct{}

// Local marks the context of connections from this computer, which hold the
// host token. It is for the local server's BaseContext.
func Local(ctx context.Context) context.Context { return context.WithValue(ctx, callerKey{}, Shell) }

// Context marks the context of a tunnel connection with its device, for
// api.Server.ServeConn. A connection with neither mark may not call a
// devices method.
func (s *Store) Context(ctx context.Context, peer secure.PublicKeys) context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ""
	for _, d := range s.data.Devices {
		if bytes.Equal(d.MLDSA, peer.MLDSA) {
			id = d.ID
		}
	}
	return context.WithValue(ctx, callerKey{}, id)
}

// Record writes to the audit log something the connection's device did. target
// must hold no secret.
func (s *Store) Record(ctx context.Context, action, target string) {
	by, _ := ctx.Value(callerKey{}).(string)
	s.audit.Write(Entry{DeviceID: by, Action: action, Target: target, Outcome: OutcomeOK})
}

// Caller is the device of a connection, or Shell for one on this computer.
func Caller(ctx context.Context) (string, error) {
	id, _ := ctx.Value(callerKey{}).(string)
	if id == "" {
		return "", api.Errorf(proto.CodeForbidden, "this connection has no device")
	}
	return id, nil
}

func apiError(err error) error {
	switch {
	case errors.Is(err, ErrNoDevice):
		return api.Errorf(proto.CodeNotFound, "%v", err)
	case errors.Is(err, ErrNotAllowed), errors.Is(err, ErrLocalOnly), errors.Is(err, ErrOwnerAtComputer), errors.Is(err, ErrCodeUnchecked), errors.Is(err, ErrConfirmAtComputer):
		return api.Errorf(proto.CodeForbidden, "%v", err)
	case errors.Is(err, ErrUnreadable):
		return api.Errorf(proto.CodeUnavailable, "%v", err)
	}
	return err
}

func wire(d Info, host secure.PublicKeys) proto.Device {
	p := d.Device
	p.Pending, p.Connected = d.Pending, d.Connected
	p.AddedAt, p.ExpiresAt, p.VerifiedBy = stamp(d.AddedAt), stamp(d.ExpiresAt), d.VerifiedBy
	p.SafetyCode, p.Fingerprint = []string{}, d.Fingerprint
	if len(host.MLDSA) > 0 {
		c := secure.SafetyCode(host, d.code)
		p.SafetyCode = c[:]
	}
	return p
}

// Register adds the devices methods to srv, except those RegisterGrants adds.
// host gives the host's public keys, and is empty before remote access was ever
// enabled.
func Register(srv *api.Server, s *Store, host func() secure.PublicKeys) {
	wireAll := func(in []Info) []proto.Device {
		keys := host()
		out := []proto.Device{}
		for _, d := range in {
			out = append(out, wire(d, keys))
		}
		return out
	}
	srv.Handle("devices.list", api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.DeviceList, error) {
		res := proto.DeviceList{Notices: []proto.DeviceNotice{}}
		self, err := Caller(ctx)
		if err != nil {
			return res, err
		}
		list, err := s.List()
		if err != nil {
			return res, apiError(err)
		}
		res.Self, res.Devices, res.EmailPairing = self, wireAll(list), s.EmailPairing()
		for _, n := range s.Notices() {
			res.Notices = append(res.Notices, proto.DeviceNotice{ID: n.ID, Kind: n.Kind, DeviceID: n.DeviceID, Device: n.Device, By: n.By, At: stamp(n.At)})
		}
		return res, nil
	}))
	srv.Handle("devices.setEmailPairing", api.Func(func(ctx context.Context, _ *api.Conn, p proto.EmailPairingParams) (proto.Empty, error) {
		by, err := Caller(ctx)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, apiError(s.SetEmailPairing(p.On, by))
	}))
	srv.Handle("devices.rename", api.Func(func(ctx context.Context, _ *api.Conn, p proto.RenameParams) (proto.Empty, error) {
		by, err := Caller(ctx)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, apiError(s.Rename(p.ID, p.Name, by))
	}))
	srv.Handle("devices.confirm", api.Func(func(ctx context.Context, _ *api.Conn, p proto.ConfirmParams) (proto.Empty, error) {
		by, err := Caller(ctx)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, apiError(s.Confirm(p.ID, by, p.Fingerprint))
	}))
	srv.Handle("devices.revoke", api.Func(func(ctx context.Context, _ *api.Conn, p proto.IDParams) (proto.RevokeResult, error) {
		var res proto.RevokeResult
		by, err := Caller(ctx)
		if err != nil {
			return res, err
		}
		// A device that revokes itself must still have the revoke finish.
		out, err := s.Revoke(p.ID, by)
		res.NotSaved = errors.Is(err, ErrNotSaved)
		if err != nil && !res.NotSaved {
			return res, apiError(err)
		}
		res.Removed, res.Others, res.Warning = wireAll(out.Removed), wireAll(out.Others), RevokeWarning
		return res, nil
	}))
	srv.Handle("devices.audit", api.Func(func(ctx context.Context, _ *api.Conn, p proto.AuditParams) (proto.AuditList, error) {
		res := proto.AuditList{Entries: []proto.AuditEntry{}}
		if _, err := Caller(ctx); err != nil {
			return res, err
		}
		if p.Limit <= 0 || p.Limit > maxAuditSent {
			p.Limit = defaultAuditList
		}
		entries, err := s.audit.List(Filter{Action: p.Action, DeviceID: p.DeviceID, Limit: p.Limit})
		for _, e := range entries {
			res.Entries = append(res.Entries, proto.AuditEntry{Time: e.Time, DeviceID: e.DeviceID, Action: e.Action, Target: e.Target, Outcome: e.Outcome, Count: e.Count})
		}
		return res, err
	}))
	srv.Handle("devices.auditDownload", api.Func(func(ctx context.Context, c *api.Conn, _ proto.Empty) (proto.StreamResult, error) {
		if _, err := Caller(ctx); err != nil {
			return proto.StreamResult{}, err
		}
		data, err := s.audit.Download()
		if err != nil {
			return proto.StreamResult{}, err
		}
		id, err := c.Stream(ctx, func(st *api.Stream) error {
			_, _ = st.Write(data)
			return nil
		})
		return proto.StreamResult{Stream: id}, err
	}))
}

// IsLocal reports whether a call came from this computer.
func IsLocal(ctx context.Context) bool {
	id, _ := ctx.Value(callerKey{}).(string)
	return id == Shell
}
