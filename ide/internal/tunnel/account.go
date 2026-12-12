package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/account"
	"github.com/jmwri/flockdeck/ide/internal/api"
)

// refusal is an answer from the account API that was not a 2xx, kept with its
// status for a caller that treats one status differently.
type refusal struct {
	status int
	text   string
}

func (e *refusal) Error() string { return e.text }

// Details asks the relay about the account. It works while remote access is
// off, for a host that has registered before.
func (r *Remote) Details(ctx context.Context) (account.Info, error) {
	var info account.Info
	// Settings waits on this, so a relay that does not answer costs seconds,
	// not a request timeout.
	ctx, cancel := context.WithTimeout(ctx, accountTimeout)
	defer cancel()
	var answer struct {
		Desktops   int    `json:"desktops"`
		Subscribed bool   `json:"subscribed"`
		Email      string `json:"email"`
		Plan       *struct {
			Name string `json:"name"`
		} `json:"plan"`
	}
	if err := r.relay(ctx, http.MethodGet, "host/account", nil, &answer); err != nil {
		return info, err
	}
	info.Email, info.Subscribed = printable(answer.Email), answer.Subscribed
	info.Desktops = answer.Desktops
	if answer.Plan != nil {
		info.Plan = printable(answer.Plan.Name)
	}
	return info, nil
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
		return "", time.Time{}, account.ErrBillingUnsupported
	}
	if err != nil {
		return "", time.Time{}, err
	}
	// The page opens whatever it is given, so only a web address goes on.
	u, err := url.Parse(link.URL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && api.LoopbackHost(hostPort(u)))) {
		return "", time.Time{}, errors.New(errUnreadable)
	}
	return link.URL, link.ExpiresAt, nil
}

// What the account calls say when the relay does not give an answer of its
// own. Settings shows them under the button that was pressed, so they name
// Flockdeck Remote, not the relay, and say what to do next.
const (
	errUnreachable = "Flockdeck Remote could not be reached. Check that this computer is online, then try again."
	errNoMessage   = "Flockdeck Remote could not do that. Try again in a few minutes."
	errUnreadable  = "Flockdeck could not read Flockdeck Remote's answer. Check for a Flockdeck update, then try again."
)

// relay is one call to the relay's account API as this host. That API is the
// relay's own, beside the IDE's tunnel calls. A refusal carries the relay's
// own message, which is written for a person.
func (r *Remote) relay(ctx context.Context, method, path string, body, answer any) error {
	r.mu.Lock()
	set := r.set
	r.mu.Unlock()
	if set.Credential == "" || set.Relay == "" {
		return account.ErrNotRegistered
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
		return errors.New(errUnreachable)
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
			return &refusal{resp.StatusCode, errNoMessage}
		}
		return &refusal{resp.StatusCode, printable(e.Error)}
	}
	if answer == nil {
		return nil
	}
	if err := json.NewDecoder(data).Decode(answer); err != nil {
		return errors.New(errUnreadable)
	}
	return nil
}

// Account says whose account this machine is on, for a person to read: the
// relay's masked email address, or that there is none.
func (r *Remote) Account(ctx context.Context) (string, error) {
	r.mu.Lock()
	set := r.set
	r.mu.Unlock()
	if !set.Enabled || set.Credential == "" {
		return "", ErrDisabled
	}
	ctx, cancel := context.WithTimeout(ctx, accountTimeout)
	defer cancel()
	var answer struct {
		Email string `json:"email"`
	}
	if err := r.relay(ctx, http.MethodGet, "host/account", nil, &answer); err != nil {
		return "", err
	}
	if answer.Email == "" {
		return "no email address", nil
	}
	return printable(answer.Email), nil
}

// printable makes the relay's text safe for a terminal.
func printable(s string) string {
	out := []rune(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s))
	return string(out[:min(len(out), 300)])
}
