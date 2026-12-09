package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// ErrNotRegistered is the answer when this host has no credential at a relay.
var ErrNotRegistered = errors.New("this computer is not registered with a relay")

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
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, (&url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/api/v1/" + path}).String(), in)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+set.Credential)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// A redirect would take the credential somewhere that was not chosen.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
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
			return fmt.Errorf("the relay answered %d", resp.StatusCode)
		}
		return fmt.Errorf("the relay said: %s", printable(e.Error))
	}
	if answer == nil {
		return nil
	}
	if err := json.NewDecoder(data).Decode(answer); err != nil {
		return errors.New("the relay's answer could not be read")
	}
	return nil
}
