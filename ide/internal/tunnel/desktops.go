package tunnel

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/account"
)

// Desktops lists the computers on this computer's account.
func (r *Remote) Desktops(ctx context.Context) ([]account.Desktop, error) {
	var answer struct {
		Hosts []struct {
			ID       string    `json:"id"`
			Name     string    `json:"name"`
			Online   bool      `json:"online"`
			Self     bool      `json:"self"`
			LastSeen time.Time `json:"lastSeen"`
		} `json:"hosts"`
	}
	if err := r.relay(ctx, http.MethodGet, "host/devices", nil, &answer); err != nil {
		return nil, err
	}
	out := make([]account.Desktop, 0, len(answer.Hosts))
	for _, h := range answer.Hosts {
		// The id is printed as it is, and named in the next request.
		if !validTunnelID(h.ID) {
			continue
		}
		out = append(out, account.Desktop{ID: h.ID, Name: printable(h.Name), Online: h.Online, Self: h.Self, LastSeen: h.LastSeen})
	}
	return out, nil
}

// RemoveDesktop takes another desktop off the account. The relay takes with
// it everything it added unless the body is JSON naming what goes, so the body
// is always sent, and nil names nothing.
func (r *Remote) RemoveDesktop(ctx context.Context, id string, cascade []string) error {
	if cascade == nil {
		cascade = []string{}
	}
	body := struct {
		Cascade []string `json:"cascade"`
	}{cascade}
	err := r.relay(ctx, http.MethodDelete, "host/hosts/"+url.PathEscape(id), body, nil)
	var refused *refusal
	if errors.As(err, &refused) && refused.status == http.StatusNotFound {
		return account.ErrNoSuchDesktop
	}
	return err
}

// Unregister takes this computer off its account, then turns remote access
// off and forgets the credential, so that turning it on again registers
// afresh. A relay that already refuses the credential has forgotten this
// computer. Anything else the relay says leaves everything as it was.
func (r *Remote) Unregister(ctx context.Context) error {
	err := r.relay(ctx, http.MethodDelete, "host", nil, nil)
	if err != nil && !errors.Is(err, ErrCredential) && !errors.Is(err, account.ErrNotRegistered) {
		return err
	}
	return r.forget(ctx)
}

// DeleteAccount deletes this computer's account with every desktop on it,
// then forgets the credential as Unregister does. A relay that already
// refuses the credential has deleted the account; one that answers 409 is
// refusing an account with a running subscription. Anything else leaves
// everything as it was.
func (r *Remote) DeleteAccount(ctx context.Context) (int, error) {
	var answer struct {
		Desktops int `json:"desktops"`
	}
	err := r.relay(ctx, http.MethodDelete, "host/account", nil, &answer)
	var refused *refusal
	switch {
	case errors.As(err, &refused) && refused.status == http.StatusConflict:
		return 0, account.ErrSubscribed
	case err != nil && !errors.Is(err, ErrCredential) && !(refused != nil && refused.status == http.StatusNotFound):
		return 0, err
	}
	return answer.Desktops, r.forget(ctx)
}

// forget turns remote access off and drops the credential, so that turning it
// on again registers afresh.
func (r *Remote) forget(ctx context.Context) error {
	if err := r.Disable(ctx); err != nil {
		return err
	}
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	set := r.set
	r.mu.Unlock()
	set.Enabled, set.Credential = false, ""
	return r.save(set)
}

// JoinCode makes a one-time code that puts another computer on this account.
func (r *Remote) JoinCode(ctx context.Context) (string, time.Time, error) {
	var answer struct {
		Code      string    `json:"code"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	if err := r.relay(ctx, http.MethodPost, "host/pairings", map[string]string{"kind": "host"}, &answer); err != nil {
		return "", time.Time{}, err
	}
	if answer.Code == "" {
		return "", time.Time{}, errors.New(errUnreadable)
	}
	return printable(answer.Code), answer.ExpiresAt, nil
}
