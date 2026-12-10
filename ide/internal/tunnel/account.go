package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
)

// ErrNotRegistered is the answer when this host has no credential at a relay.
var ErrNotRegistered = errors.New("this computer is not registered with a relay")

// ErrBillingUnsupported is the answer of a relay with no billing, and of one
// too old to have the route. The relay's own page is then what is left.
var ErrBillingUnsupported = errors.New("this relay cannot open billing from here")

// refusal is an answer from the account API that was not a 2xx, kept with its
// status for a caller that treats one status differently.
type refusal struct {
	status int
	text   string
}

func (e *refusal) Error() string { return e.text }

// AccountInfo is what the relay says of this host's account.
type AccountInfo struct {
	Email, Plan, SignIn, EmailPairing string
	Subscribed                        bool
	Desktops, Devices                 int
}

// Details asks the relay about the account. It works while remote access is
// off, for a host that has registered before.
func (r *Remote) Details(ctx context.Context) (AccountInfo, error) {
	var info AccountInfo
	// Settings waits on this, so a relay that does not answer costs seconds,
	// not a request timeout for each of the calls.
	ctx, cancel := context.WithTimeout(ctx, accountTimeout)
	defer cancel()
	var account struct {
		Desktops   int    `json:"desktops"`
		Devices    int    `json:"devices"`
		Subscribed bool   `json:"subscribed"`
		Email      string `json:"email"`
		Plan       *struct {
			Name string `json:"name"`
		} `json:"plan"`
	}
	if err := r.relay(ctx, http.MethodGet, "host/account", nil, &account); err != nil {
		return info, err
	}
	info.Email, info.Subscribed = printable(account.Email), account.Subscribed
	info.Desktops, info.Devices = account.Desktops, account.Devices
	if account.Plan != nil {
		info.Plan = printable(account.Plan.Name)
	}
	// Either may be missing on a relay that does not offer it.
	var pairing struct {
		Available bool   `json:"available"`
		Mode      string `json:"mode"`
	}
	if r.relay(ctx, http.MethodGet, "host/email-pairing", nil, &pairing) == nil && pairing.Available {
		info.EmailPairing = printable(pairing.Mode)
	}
	var config struct {
		SignIn *struct {
			Provider string `json:"provider"`
		} `json:"signIn"`
	}
	if r.relay(ctx, http.MethodGet, "config", nil, &config) == nil && config.SignIn != nil {
		info.SignIn = printable(config.SignIn.Provider)
	}
	return info, nil
}

// SetEmailPairing sets whether a device can ask to pair by email.
func (r *Remote) SetEmailPairing(ctx context.Context, mode string) error {
	return r.relay(ctx, http.MethodPut, "host/email-pairing", map[string]string{"mode": mode}, nil)
}

// BillingLink asks the relay for a link to this account's subscribe or billing
// page. The link signs its holder in to that page for ten minutes and works
// once, so it must not be logged or kept.
func (r *Remote) BillingLink(ctx context.Context) (string, time.Time, error) {
	var link struct {
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	err := r.relay(ctx, http.MethodPost, "host/billing/link", nil, &link)
	var no *refusal
	if errors.As(err, &no) && (no.status == http.StatusNotFound || no.status == http.StatusMethodNotAllowed) {
		return "", time.Time{}, ErrBillingUnsupported
	}
	if err != nil {
		return "", time.Time{}, err
	}
	// The page opens whatever it is given, so only a web address goes on.
	u, err := url.Parse(link.URL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && api.LoopbackHost(hostPort(u)))) {
		return "", time.Time{}, errors.New("the relay's answer could not be read")
	}
	return link.URL, link.ExpiresAt, nil
}

// relay is one call to the relay's account API as this host. That API is the
// relay's own, beside the IDE's tunnel calls.
func (r *Remote) relay(ctx context.Context, method, path string, body, answer any) error {
	r.mu.Lock()
	set := r.set
	r.mu.Unlock()
	if set.Credential == "" || set.Relay == "" {
		return ErrNotRegistered
	}
	// Checked as the tunnel checks it, before the credential goes anywhere.
	base, err := apiBase(set.Relay)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	resp, err := send(ctx, noRedirect, method, (&url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/api/v1/" + path}).String(), set.Credential, body)
	if err != nil {
		return errors.New("the relay could not be reached")
	}
	defer resp.Body.Close()
	data := io.LimitReader(resp.Body, 64<<10)
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrCredential
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(data).Decode(&e)
		if e.Error == "" {
			return &refusal{resp.StatusCode, fmt.Sprintf("the relay answered %d", resp.StatusCode)}
		}
		return &refusal{resp.StatusCode, "the relay said: " + printable(e.Error)}
	}
	if answer == nil {
		return nil
	}
	if err := json.NewDecoder(data).Decode(answer); err != nil {
		return errors.New("the relay's answer could not be read")
	}
	return nil
}
