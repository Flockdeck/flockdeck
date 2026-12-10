package account

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// ConfirmDelete is what the person types to delete the account. Every client
// asks for it, so the account never goes on one click or keystroke.
const ConfirmDelete = "delete"

// ErrSubscribed is the relay's answer for an account whose subscription is
// still running. The relay does not cancel subscriptions, so it refuses to
// delete an account that would go on being billed.
var ErrSubscribed = errors.New("the account has a running subscription")

const subscribedText = "This account has a subscription, and deleting the account does not cancel it. " +
	"Cancel it from Billing first. The account can be deleted once the period you paid for has ended."

// DeleteAccount deletes the relay account with every desktop on it, this
// computer included, once confirm is ConfirmDelete, and returns how many
// desktops went. This computer's credential is forgotten and remote access
// turns off; paired devices are kept. A subscribed account is refused before
// anything is disconnected. local says whether the asker is at this computer:
// one that is not is answered before its connection, which goes through the
// relay, closes.
func (s *Service) DeleteAccount(ctx context.Context, confirm string, local bool) (int, error) {
	if strings.TrimSpace(confirm) != ConfirmDelete {
		return 0, api.Errorf(proto.CodeInvalid, "Type %s to confirm.", ConfirmDelete)
	}
	info, err := s.Deletable(ctx)
	if err != nil {
		return 0, err
	}
	s.o.Record(ctx, "delete account", "")
	if local {
		n, err := s.deleteAccount(ctx)
		return n, failed(err)
	}
	time.AfterFunc(replyFirst, func() {
		if _, err := s.deleteAccount(context.Background()); err != nil {
			s.o.Log.Printf("remote: deleting the account: %v", err)
		}
	})
	return info.Desktops, nil
}

// Deletable is what deleting the account would remove, and ErrSubscribed's
// answer while a subscription runs, so a command can refuse before it asks
// the person to type anything.
func (s *Service) Deletable(ctx context.Context) (Info, error) {
	info, err := s.o.Tunnel.Details(ctx)
	if err == nil && info.Subscribed {
		err = ErrSubscribed
	}
	return info, failed(err)
}

// deleteAccount disconnects the devices first, while the relay can still be
// told to drop their routes, then deletes the account.
func (s *Service) deleteAccount(ctx context.Context) (int, error) {
	if s.o.Disconnect != nil {
		s.o.Disconnect(ctx)
	}
	return s.o.Tunnel.DeleteAccount(ctx)
}
