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
}

// RemoteStatus is what "remote status" shows.
type RemoteStatus struct {
	Enabled, Connected         bool
	Relay, ClientOrigin, Error string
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
	host    *Host // nil when not running
	stop    context.CancelFunc
	done    chan struct{}
	parent  context.Context
}

// NewRemote reads the saved settings. cfg is as for New, without RelayURL and
// Credential, and with StateDir the state directory. name is what this machine
// registers with the relay as. Nothing is dialled until Start or Enable.
func NewRemote(cfg Config, name string) *Remote {
	r := &Remote{cfg: cfg, name: name, parent: context.Background()}
	b, err := os.ReadFile(filepath.Join(cfg.StateDir, remoteFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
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

// Enable switches remote access on: it makes the host's identity if there is
// none, registers with the relay if it has no credential for it, and starts
// dialling. An empty relayURL means the one used before, or the default.
// Enabling what is already running does nothing.
func (r *Remote) Enable(ctx context.Context, relayURL string) error {
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	set, host, loadErr := r.set, r.host, r.loadErr
	r.mu.Unlock()
	if loadErr != nil {
		return fmt.Errorf("tunnel: %s: %w", remoteFile, loadErr)
	}
	relayURL = strings.TrimSuffix(relayURL, "/")
	if relayURL == "" {
		relayURL = set.Relay
	}
	if relayURL == "" {
		relayURL = DefaultRelay
	}
	var refused bool
	if host != nil {
		_, last := host.Status()
		refused = errors.Is(last, ErrCredential)
		if relayURL == set.Relay && !refused {
			return nil
		}
	}
	if _, err := secure.EnsureHostIdentity(r.cfg.StateDir); err != nil {
		return err
	}
	if relayURL != set.Relay || refused {
		set.Credential = ""
	}
	set.Relay = relayURL
	// Checks the URL before anything is sent to it.
	check := r.config(set)
	if check.Credential == "" {
		check.Credential = "none yet"
	}
	if _, err := New(check); err != nil {
		return err
	}
	if set.Credential == "" {
		var err error
		if set.Credential, err = register(ctx, relayURL, r.name); err != nil {
			return err
		}
	}
	set.Enabled = true
	if err := r.save(set); err != nil {
		return err
	}
	r.halt()
	return r.run(set)
}

// Disable closes every remote connection and removes the routes at the relay.
// The device list and the credential are kept.
func (r *Remote) Disable(ctx context.Context) error {
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	set := r.set
	r.mu.Unlock()
	set.Enabled = false
	host := r.halt()
	if host != nil {
		// What the relay still holds opens tunnels that nothing answers.
		if err := host.RemoveRoutes(ctx); err != nil {
			host.cfg.Log.Printf("tunnel: the relay still has the routes: %v", err)
		}
	}
	return r.save(set)
}

// Close ends every connection, leaving the settings as they are.
func (r *Remote) Close() {
	r.op.Lock()
	defer r.op.Unlock()
	r.halt()
}

// Status is the state now.
func (r *Remote) Status() RemoteStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := RemoteStatus{Enabled: r.set.Enabled, Relay: r.set.Relay, ClientOrigin: r.set.ClientOrigin}
	if s.ClientOrigin == "" {
		s.ClientOrigin = DefaultClientOrigin
	}
	err := r.loadErr
	if r.host != nil {
		s.Connected, err = r.host.Status()
	}
	if err != nil {
		s.Error = err.Error()
	}
	return s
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
	r.set = set
	return nil
}

// register gets a host credential from the relay. A relay that wants an invite,
// a join code or a verified email refuses, and says so.
func register(ctx context.Context, relayURL, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	body, err := json.Marshal(map[string]string{"name": name})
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
