package account

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Desktop is a computer on the relay account.
type Desktop struct {
	ID, Name     string
	Online, Self bool
	LastSeen     time.Time
}

// Desktops is what the account's desktops need of the tunnel.
type Desktops interface {
	Desktops(ctx context.Context) ([]Desktop, error)
	// RemoveDesktop takes another desktop off the account, and with it the
	// desktops and devices it added that cascade names. Nil and empty name
	// none.
	RemoveDesktop(ctx context.Context, id string, cascade []string) error
	// Unregister takes this computer off the account, forgets its credential
	// and turns remote access off.
	Unregister(ctx context.Context) error
	// JoinCode makes a one-time code that puts another computer on the account.
	JoinCode(ctx context.Context) (code string, expires time.Time, err error)
	// DeleteAccount deletes the account with every desktop on it, this
	// computer included, then forgets this computer's credential and turns
	// remote access off. It returns how many desktops went. A subscribed
	// account is ErrSubscribed.
	DeleteAccount(ctx context.Context) (desktops int, err error)
}

// Service is the account's desktops.
type Service struct{ o Options }

// New returns the desktops of the account o.Tunnel is on.
func New(o Options) *Service { return &Service{o: o} }

// failed is err as the client is told it, and nil for nil.
func failed(err error) error {
	var coded *proto.Error
	switch {
	case err == nil, errors.As(err, &coded):
		return err
	case errors.Is(err, ErrNotRegistered):
		return api.Errorf(proto.CodeConflict, "This computer is not on a relay account. Turn remote access on first.")
	case errors.Is(err, ErrNoSuchDesktop):
		return api.Errorf(proto.CodeNotFound, "That desktop is not on the account any more.")
	case errors.Is(err, ErrSubscribed):
		return api.Errorf(proto.CodeConflict, subscribedText)
	}
	return api.Errorf(proto.CodeUnavailable, "%v", err)
}

// ErrNoSuchDesktop is the relay's answer for a desktop that is not on the account.
var ErrNoSuchDesktop = errors.New("there is no such desktop")

// Desktops lists the computers on the account.
func (s *Service) Desktops(ctx context.Context) ([]Desktop, error) {
	list, err := s.o.Tunnel.Desktops(ctx)
	if err != nil {
		return nil, failed(err)
	}
	return list, nil
}

// RemoveDesktop takes a desktop off the account, and nothing it added. ref is
// its id or name, and empty for this computer. local says whether the asker is
// at this computer; one that is not may remove only this computer. When it is
// this computer, left is true, and an asker through the relay is answered
// before its connection closes.
func (s *Service) RemoveDesktop(ctx context.Context, ref string, local bool) (left bool, err error) {
	found, err := s.Find(ctx, ref)
	if err != nil {
		return false, err
	}
	if !found.Self && !local {
		return false, api.ErrAtThisComputer
	}
	s.o.Record(ctx, "remove desktop", found.Name)
	if !found.Self {
		// The relay takes everything the desktop added unless told none.
		return false, failed(s.o.Tunnel.RemoveDesktop(ctx, found.ID, []string{}))
	}
	if local {
		return true, failed(s.leave(ctx))
	}
	time.AfterFunc(replyFirst, func() {
		if err := s.leave(context.Background()); err != nil {
			s.o.Log.Printf("remote: removing this computer from the account: %v", err)
		}
	})
	return true, nil
}

// Find is the desktop whose id or name is ref, and this computer for "". A
// name two desktops share is refused rather than guessed.
func (s *Service) Find(ctx context.Context, ref string) (Desktop, error) {
	list, err := s.Desktops(ctx)
	if err != nil {
		return Desktop{}, err
	}
	var named []Desktop
	for _, d := range list {
		switch {
		case ref == "" && d.Self, ref != "" && d.ID == ref:
			return d, nil
		case ref != "" && strings.EqualFold(d.Name, ref):
			named = append(named, d)
		}
	}
	switch len(named) {
	case 0:
		return Desktop{}, failed(ErrNoSuchDesktop)
	case 1:
		return named[0], nil
	}
	return Desktop{}, api.Errorf(proto.CodeConflict, "More than one desktop is called %q. Name it by its id, which flockdeck remote desktops shows.", ref)
}

// leave takes this computer off the account. The devices are disconnected
// first, while the relay can still be told to drop their routes.
func (s *Service) leave(ctx context.Context) error {
	if s.o.Disconnect != nil {
		s.o.Disconnect(ctx)
	}
	return s.o.Tunnel.Unregister(ctx)
}

// JoinCode makes a code that puts another computer on this account. Only an
// asker at this computer may: local says whether it is.
func (s *Service) JoinCode(ctx context.Context, local bool) (string, time.Time, error) {
	if !local {
		return "", time.Time{}, api.ErrAtThisComputer
	}
	code, expires, err := s.o.Tunnel.JoinCode(ctx)
	if err != nil {
		return "", time.Time{}, failed(err)
	}
	s.o.Record(ctx, "join code", "")
	return code, expires, nil
}
