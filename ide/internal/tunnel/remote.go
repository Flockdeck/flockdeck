package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/internal/store"
)

// Where the hosted service is. Both can only be changed in remote.json or by
// "remote enable --relay", never by anything the relay says (section 1).
const (
	DefaultRelay        = "https://remote.flockdeck.ai"
	DefaultClientOrigin = "https://app.flockdeck.ai"
)

const remoteFile = "remote.json"

// ErrDisabled is the answer to what needs remote access while it is not
// running.
var ErrDisabled = errors.New("remote access is not enabled")

// settings is remote.json in the state directory.
type settings struct {
	Enabled      bool   `json:"enabled"`
	Relay        string `json:"relay"`
	Credential   string `json:"credential"`
	ClientOrigin string `json:"clientOrigin,omitempty"`
	// Imported says the credential came from the previous version's
	// remote.json. It is kept until the credential is replaced.
	Imported bool `json:"imported,omitempty"`
}

// RemoteStatus is what "remote status" shows.
type RemoteStatus struct {
	Enabled, Connected         bool
	Relay, ClientOrigin, Error string
	Refused                    bool // the relay no longer accepts the credential
	// Imported is true while the account in use is the one the previous
	// version of the app had.
	Imported bool
	// Verify is set while a registration waits for the person to verify
	// their email.
	Verify *Verify
}

// Remote is remote access as the running host switches it on and off, and the
// only writer of remote.json.
type Remote struct {
	cfg  Config
	name string

	op sync.Mutex // one of Start, Enable, Disable and Close at a time

	mu      sync.Mutex
	set     settings
	loadErr error // remote.json is there and cannot be read
	// importErr is why the previous version's account was not carried over,
	// while there is no remote.json to replace it.
	importErr error
	host      *Host // nil when not running
	stop      context.CancelFunc
	done      chan struct{}
	parent    context.Context

	wait      *pending // a registration waiting on an email, nil when none
	verifyErr error    // why the last wait ended without a registration
}

// NewRemote reads the saved settings. cfg is as for New, without RelayURL and
// Credential, and with StateDir the state directory. name is what this machine
// registers with the relay as. Nothing is dialled until Start or Enable.
func NewRemote(cfg Config, name string) *Remote {
	r := &Remote{cfg: cfg, name: name, parent: context.Background()}
	b, err := os.ReadFile(filepath.Join(cfg.StateDir, remoteFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		r.importLegacy()
	case err != nil:
		r.loadErr = err
	default:
		if err := json.Unmarshal(b, &r.set); err != nil {
			r.set, r.loadErr = settings{}, err
		}
	}
	return r
}

// Start dials if remote access was left enabled. ctx bounds every connection
// made from here on, so it is the host's own lifetime.
func (r *Remote) Start(ctx context.Context) error {
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	r.parent = ctx
	set, err := r.set, r.loadErr
	r.mu.Unlock()
	if err != nil {
		return fmt.Errorf("tunnel: %s: %w", remoteFile, err)
	}
	if !set.Enabled {
		return nil
	}
	return r.run(set)
}

// EnableOptions is what "remote enable" may be given.
type EnableOptions struct {
	Relay, ClientOrigin string
	Join, Invite        string
}

// checkOrigin is the origin of the browser client: https, or http on this
// computer, and nothing after the host. Pairing links point at it and passkeys
// belong to it, so only the person at the machine sets it.
func checkOrigin(s string) (string, error) {
	s = strings.TrimSuffix(s, "/")
	u, err := url.Parse(s)
	local := err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
	if err != nil || u.Host == "" || !(u.Scheme == "https" || u.Scheme == "http" && local) ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || s != strings.ToLower(s) {
		return "", errors.New("tunnel: the client origin is https:// and a host in lower case, and nothing else")
	}
	return s, nil
}

// Enable switches remote access on: it makes the host's identity if there is
// none, registers with the relay if it has no credential for it, and starts
// dialling. An empty relayURL means the one used before, or the default.
// Enabling what is already running does nothing, except to save a new client
// origin.
func (r *Remote) Enable(ctx context.Context, o EnableOptions) (note string, _ error) {
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	set, host, loadErr, importErr := r.set, r.host, r.loadErr, r.importErr
	r.mu.Unlock()
	if loadErr != nil {
		return "", fmt.Errorf("tunnel: %s: %w", remoteFile, loadErr)
	}
	// Registering now would make a second account in place of the old one, so
	// it takes a relay, join code or invite to do that.
	if importErr != nil && o.Relay == "" && o.Join == "" && o.Invite == "" {
		r.importLegacy()
		r.mu.Lock()
		set, importErr = r.set, r.importErr
		r.mu.Unlock()
		if importErr != nil {
			return "", importErr
		}
	}
	relayURL := strings.TrimSuffix(o.Relay, "/")
	if relayURL == "" {
		relayURL = set.Relay
	}
	if relayURL == "" {
		relayURL = DefaultRelay
	}
	origin := set.ClientOrigin
	if o.ClientOrigin != "" {
		var err error
		if origin, err = checkOrigin(o.ClientOrigin); err != nil {
			return "", err
		}
	}
	const unused = "This machine is already registered with the relay, so the join code or invite was not used."
	given := o.Join != "" || o.Invite != ""
	var refused bool
	if host != nil {
		_, last := host.Status()
		refused = errors.Is(last, ErrCredential)
		if relayURL == set.Relay && !refused {
			if given {
				note = unused
			}
			if origin != set.ClientOrigin {
				set.ClientOrigin = origin
				if err := r.save(set); err != nil {
					return "", err
				}
			}
			return note, nil
		}
	}
	if _, err := secure.EnsureHostIdentity(r.cfg.StateDir); err != nil {
		return "", err
	}
	if relayURL != set.Relay || refused {
		set.Credential, set.Imported = "", false
	}
	set.Relay, set.ClientOrigin = relayURL, origin
	// Checks the URL before anything is sent to it.
	check := r.config(set)
	if check.Credential == "" {
		check.Credential = "none yet"
	}
	if _, err := New(check); err != nil {
		return "", err
	}
	if set.Credential == "" {
		// A join code is the account's own permission and needs no email.
		if o.Join == "" {
			if r.waiting(relayURL) {
				return "", nil
			}
			start, ttl, err := startVerification(ctx, relayURL)
			if err != nil {
				return "", err
			}
			if start != nil {
				r.wait4(set, start, ttl, o.Invite)
				return "", nil
			}
		}
		var err error
		if set.Credential, err = register(ctx, relayURL, r.name, o.Join, o.Invite, ""); err != nil {
			return "", err
		}
	} else if given {
		note = unused
	}
	set.Enabled = true
	if err := r.save(set); err != nil {
		return "", err
	}
	r.halt()
	return note, r.run(set)
}

// Disable closes every remote connection and removes the routes at the relay.
// The device list is kept, and so is the credential unless the relay refused
// it: enabling again then registers afresh.
func (r *Remote) Disable(ctx context.Context) error {
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	set, importErr := r.set, r.importErr
	r.mu.Unlock()
	set.Enabled = false
	r.cancelWait()
	if importErr != nil {
		// Off already. A settings file would end the import's retries.
		return nil
	}
	host := r.halt()
	if host != nil {
		if _, last := host.Status(); errors.Is(last, ErrCredential) {
			set.Credential, set.Imported = "", false
		} else if err := host.RemoveRoutes(ctx); err != nil {
			// What the relay still holds opens tunnels that nothing answers.
			host.cfg.Log.Printf("tunnel: the relay still has the routes: %v", err)
		}
	}
	return r.save(set)
}

// Close ends every connection, leaving the settings as they are.
func (r *Remote) Close() {
	r.op.Lock()
	defer r.op.Unlock()
	r.cancelWait()
	r.halt()
}

// Status is the state now.
func (r *Remote) Status() RemoteStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := RemoteStatus{Enabled: r.set.Enabled, Relay: r.set.Relay, ClientOrigin: r.set.ClientOrigin, Imported: r.set.Imported && r.set.Credential != ""}
	if s.ClientOrigin == "" {
		s.ClientOrigin = DefaultClientOrigin
	}
	err := r.loadErr
	if err == nil {
		err = r.importErr
	}
	if r.host != nil {
		s.Connected, err = r.host.Status()
	}
	if r.wait != nil {
		v := r.wait.Verify
		s.Verify = &v
	} else if err == nil && r.verifyErr != nil && !r.set.Enabled {
		err = r.verifyErr
	}
	if err != nil {
		s.Error = err.Error()
		s.Refused = errors.Is(err, ErrCredential)
	}
	return s
}

// Retry is Host.Retry; with remote access off there is nothing to retry.
func (r *Remote) Retry() {
	if h := r.running(); h != nil {
		h.Retry()
	}
}

func (r *Remote) running() *Host {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.host
}

// OpenRendezvous is Host.OpenRendezvous, or ErrDisabled.
func (r *Remote) OpenRendezvous(ctx context.Context, hash string, ttl time.Duration) error {
	if h := r.running(); h != nil {
		return h.OpenRendezvous(ctx, hash, ttl)
	}
	return ErrDisabled
}

// CloseRendezvous is Host.CloseRendezvous. While disabled there is none.
func (r *Remote) CloseRendezvous(ctx context.Context) error {
	if h := r.running(); h != nil {
		return h.CloseRendezvous(ctx)
	}
	return nil
}

// SetRoutes is Host.SetRoutes. While disabled it does nothing: the whole set
// goes on the next connect.
func (r *Remote) SetRoutes(ctx context.Context, routes []Route) error {
	if h := r.running(); h != nil {
		return h.SetRoutes(ctx, routes)
	}
	return nil
}

func (r *Remote) config(set settings) Config {
	c := r.cfg
	c.RelayURL, c.Credential = set.Relay, set.Credential
	return c
}

// run starts the host. The caller holds op.
func (r *Remote) run(set settings) error {
	host, err := New(r.config(set))
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(r.parent)
	done := make(chan struct{})
	r.host, r.stop, r.done = host, cancel, done
	go func() {
		defer close(done)
		_ = host.Run(ctx) // why it ended is in its Status
	}()
	return nil
}

// halt stops the running host, if any, and returns it. The caller holds op.
func (r *Remote) halt() *Host {
	r.mu.Lock()
	host, stop, done := r.host, r.stop, r.done
	r.host, r.stop, r.done = nil, nil, nil
	r.mu.Unlock()
	if host != nil {
		stop()
		<-done
	}
	return host
}

func (r *Remote) save(set settings) error {
	b, err := json.Marshal(set)
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(filepath.Join(r.cfg.StateDir, remoteFile), b); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.set, r.importErr = set, nil
	return nil
}

// register gets a host credential from the relay. A join code puts the machine
// on the account that made it; an invite is for a relay that makes accounts by
// invite. A relay that wants one, or a verified email, refuses and says so.
func register(ctx context.Context, relayURL, name, join, invite, verification string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	fields := map[string]string{"name": name}
	if join != "" {
		fields["join"] = join
	}
	if invite != "" {
		fields["invite"] = invite
	}
	if verification != "" {
		fields["verificationCode"] = verification
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, relayURL+"/api/v1/hosts", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("tunnel: registering with the relay: %w", err)
	}
	defer resp.Body.Close()
	var answer struct {
		Token string `json:"token"`
		Error string `json:"error"`
	}
	derr := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&answer)
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("tunnel: the relay would not register this machine (%d): %s", resp.StatusCode, printable(answer.Error))
	}
	if derr != nil || answer.Token == "" {
		return "", errors.New("tunnel: the relay's answer to registering holds no credential")
	}
	return answer.Token, nil
}

// waiting is whether a registration to relayURL already waits on an email.
func (r *Remote) waiting(relayURL string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.wait != nil && r.set.Relay == relayURL
}

// cancelWait ends a registration waiting on an email. The caller holds op.
func (r *Remote) cancelWait() {
	r.mu.Lock()
	w := r.wait
	r.wait, r.verifyErr = nil, nil
	r.mu.Unlock()
	if w != nil {
		w.cancel()
	}
}

// wait4 starts waiting for the email of a registration the relay has started,
// and registers once it is verified. Until then nothing is saved: a host that
// restarts, or is told to disable, starts over. The caller holds op.
func (r *Remote) wait4(set settings, s *started, ttl time.Duration, invite string) {
	r.cancelWait()
	r.mu.Lock()
	parent := r.parent
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, ttl)
	w := &pending{Verify: Verify{URL: s.VerifyURL, MatchCode: formatMatchCode(s.MatchCode), Expires: time.Now().Add(ttl)}, cancel: cancel}
	r.mu.Lock()
	r.wait = w
	// Status names the relay being waited on, as it does once saved.
	r.set.Relay = set.Relay
	r.mu.Unlock()
	go func() {
		defer cancel()
		err := awaitVerified(ctx, set.Relay, s.Code)
		if errors.Is(err, context.DeadlineExceeded) {
			err = errExpired
		}
		r.op.Lock()
		defer r.op.Unlock()
		r.mu.Lock()
		current := r.wait == w
		r.mu.Unlock()
		if !current || errors.Is(err, context.Canceled) {
			return
		}
		if err == nil {
			rctx, rcancel := context.WithTimeout(parent, requestTimeout)
			defer rcancel()
			var cred string
			if cred, err = register(rctx, set.Relay, r.name, "", invite, s.Code); err == nil {
				set.Credential, set.Enabled = cred, true
				if err = r.save(set); err == nil {
					r.mu.Lock()
					r.wait = nil
					r.mu.Unlock()
					r.halt()
					if err = r.run(set); err != nil {
						r.mu.Lock()
						r.verifyErr = err
						r.mu.Unlock()
					}
					return
				}
			}
		}
		r.mu.Lock()
		r.wait, r.verifyErr = nil, err
		r.mu.Unlock()
	}()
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
	// Checked as the tunnel checks it, before the credential goes anywhere.
	base, err := apiBase(set.Relay)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, accountTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, (&url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/api/v1/host/account"}).String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+set.Credential)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var answer struct {
		Email string `json:"email"`
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return "", ErrCredential
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tunnel: the relay did not say which account (%d)", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&answer); err != nil {
		return "", err
	}
	if answer.Email == "" {
		return "no email address", nil
	}
	return printable(answer.Email), nil
}

const accountTimeout = 5 * time.Second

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
