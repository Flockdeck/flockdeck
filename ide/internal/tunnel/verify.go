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
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
)

// A relay that requires a verified email (the relay's magiclink.go) does not
// take the email here. The host starts a registration and is given a poll
// code, a page to open and a match code. The person opens the page in a
// browser, types their address there, opens the link the relay mails, and
// enters the match code on that page. The host polls until the relay says
// verified, then registers with the poll code as the verification code. The
// address goes from the browser to the relay and never reaches this process,
// so there is nothing of it to log or keep.

// verifyPollInterval is how often the host asks whether the email is verified.
var verifyPollInterval = 2 * time.Second

// Verify is a registration waiting for its email to be verified.
type Verify struct {
	// URL is the relay's page to open, for the person to give an address.
	URL string
	// MatchCode is what the person enters on the page the emailed link opens,
	// as eight characters in two groups: it ties that click to this host.
	MatchCode string
	// Expires is when the relay forgets the registration.
	Expires time.Time
}

// pending is the wait for one registration. It lives in memory only: a host
// that restarts starts over, and nothing about it is written to remote.json.
type pending struct {
	Verify
	cancel context.CancelFunc
}

// started is what the relay answers to starting a registration.
type started struct {
	Code      string    `json:"code"`
	VerifyURL string    `json:"verifyUrl"`
	ExpiresAt time.Time `json:"expiresAt"`
	MatchCode string    `json:"matchCode"`
}

// formatMatchCode is a match code as shown to a person: eight characters of
// A to Z and 0 to 9 in two groups of four. Anything else is text from the
// relay that is not a code, and is not shown.
func formatMatchCode(code string) string {
	code = strings.ReplaceAll(strings.TrimSpace(code), "-", "")
	if len(code) != 8 {
		return ""
	}
	for _, r := range code {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	return code[:4] + "-" + code[4:]
}

// call is one request to the relay's registration API. It returns the status
// and the relay's own words for an error, and decodes a 2xx answer into out.
// bearer is the poll code, for the calls that take one.
func callRegistration(ctx context.Context, method, relayURL, path, bearer string, body, out any) (status int, header http.Header, err error) {
	base, err := apiBase(relayURL)
	if err != nil {
		return 0, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, (&url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/api/v1/" + path}).String(), in)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, errors.New("the relay could not be reached")
	}
	defer resp.Body.Close()
	data := io.LimitReader(resp.Body, 16<<10)
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(data).Decode(&e)
		return resp.StatusCode, resp.Header, errors.New(printable(e.Error))
	}
	if out != nil {
		if err := json.NewDecoder(data).Decode(out); err != nil {
			return resp.StatusCode, resp.Header, errors.New("the relay's answer could not be read")
		}
	}
	return resp.StatusCode, resp.Header, nil
}

// startVerification asks the relay to start a registration. It is nil, nil
// when the relay does not require a verified email.
func startVerification(ctx context.Context, relayURL string) (*started, time.Duration, error) {
	var s started
	status, header, err := callRegistration(ctx, http.MethodPost, relayURL, "register/start", "", map[string]bool{"matchCode": true}, &s)
	switch {
	case status == http.StatusNotFound:
		return nil, 0, nil
	case err != nil && status == 0:
		return nil, 0, fmt.Errorf("tunnel: starting a registration: %w", err)
	case err != nil:
		msg := err.Error()
		if msg == "" {
			msg = http.StatusText(status)
		}
		return nil, 0, fmt.Errorf("tunnel: the relay would not start a registration (%d): %s", status, msg)
	}
	u, perr := url.Parse(s.VerifyURL)
	if s.Code == "" || perr != nil || u.Host == "" || u.User != nil || strings.ContainsFunc(s.VerifyURL, func(r rune) bool { return r <= ' ' || r >= 0x7f }) ||
		(u.Scheme != "https" && !(u.Scheme == "http" && api.LoopbackHost(hostPort(u)))) {
		return nil, 0, errors.New("tunnel: the relay started a registration but sent back no usable code or page")
	}
	// The expiry is by the relay's clock, and is waited for by this one's.
	ttl := time.Until(s.ExpiresAt)
	if date, err := http.ParseTime(header.Get("Date")); err == nil {
		ttl = s.ExpiresAt.Sub(date)
	}
	if ttl <= 0 || ttl > 24*time.Hour {
		ttl = 15 * time.Minute
	}
	return &s, ttl, nil
}

// await polls until the relay says the email is verified. gone is true when
// the relay no longer has the registration.
func awaitVerified(ctx context.Context, relayURL, code string) (err error) {
	tick := time.NewTicker(verifyPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		var st struct {
			Verified bool `json:"verified"`
		}
		status, _, err := callRegistration(ctx, http.MethodGet, relayURL, "register/status", code, nil, &st)
		switch {
		case status == http.StatusNotFound || status == http.StatusGone || status == http.StatusUnauthorized:
			return errGone
		case err != nil:
			// A blip, or a limit: try again at the next tick.
		case st.Verified:
			return nil
		}
	}
}

var (
	errGone    = errors.New("the relay no longer has this registration. It may have expired, or the confirmation code may have been entered wrongly too many times. Run flockdeck remote enable again")
	errExpired = errors.New("the email was not verified in time and the registration has expired. Run flockdeck remote enable again")
)
