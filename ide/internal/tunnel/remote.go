package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/internal/guard"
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
	Refused                    bool // the relay no longer accepts the credential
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
	host    *Host // nil when not running
	stop    context.CancelFunc
	done    chan struct{}
	parent  context.Context

	pending   *pending       // a registration waiting on an email, nil when none
	verifyErr error          // why the last wait ended without a registration
	waits     sync.WaitGroup // the goroutines waiting on an email, which Close waits for

	now          func() time.Time
	reregistered time.Time // when reregister last got a credential
}

// NewRemote reads the saved settings. cfg is as for New, without RelayURL and
// Credential, and with StateDir the state directory. name is what this machine
// registers with the relay as. Nothing is dialled until Start or Enable.
func NewRemote(cfg Config, name string) *Remote {
	r := &Remote{cfg: cfg, name: name, parent: context.Background(), now: time.Now}
	if _, err := statefile.Load(filepath.Join(cfg.StateDir, remoteFile), &r.set); err != nil {
		r.set, r.loadErr = settings{}, err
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
		return fmt.Errorf("%s: %w", remoteFile, err)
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
		return "", errors.New("the client origin must be https:// followed by a lower-case host")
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
	set, host, loadErr := r.set, r.host, r.loadErr
	r.mu.Unlock()
	if loadErr != nil {
		return "", fmt.Errorf("%s: %w", remoteFile, loadErr)
	}
	relayURL := strings.TrimSuffix(o.Relay, "/")
	if relayURL == "" {
		// The relay a registration waits on, then the one used before.
		r.mu.Lock()
		if r.pending != nil {
			relayURL = r.pending.relay
		}
		r.mu.Unlock()
	}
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
		set.Credential = ""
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
		var err error
		if set.Credential, err = r.credential(ctx, set, o); err != nil || set.Credential == "" {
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
	set := r.set
	r.mu.Unlock()
	set.Enabled = false
	r.cancelWait()
	// Read before the halt, which ends the connection.
	up := r.connected() != nil
	host := r.halt()
	if host != nil {
		if _, last := host.Status(); errors.Is(last, ErrCredential) {
			set.Credential = ""
		} else if !up {
			// The relay opens no tunnel to a host it has no connection
			// from, and is sent the whole set on the next connect. Asking
			// an unreachable relay would hold this up for half a minute.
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
	r.cancelWait()
	r.halt()
	r.op.Unlock()
	// Outside op, which a wait that is ending takes to see it was cancelled.
	r.waits.Wait()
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
	if r.pending != nil {
		v := r.pending.Verify
		s.Verify = &v
		// Status names the relay being waited on, as it does once saved.
		s.Relay = r.pending.relay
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

// CloseRendezvous is Host.CloseRendezvous. While disabled there is none, and
// while the host is not connected the relay cannot pair with it: the link is
// closed in the host, which refuses a pairing connection then.
func (r *Remote) CloseRendezvous(ctx context.Context) error {
	if h := r.connected(); h != nil {
		return h.CloseRendezvous(ctx)
	}
	return nil
}

// SetRoutes is Host.SetRoutes. While disabled or not connected it does
// nothing: the whole set goes on the next connect, before which the relay
// opens no tunnel. A revoke or disable then does not wait on a relay that
// cannot be reached.
func (r *Remote) SetRoutes(ctx context.Context, routes []Route) error {
	if h := r.connected(); h != nil {
		return h.SetRoutes(ctx, routes)
	}
	return nil
}

// EmailPairingChanged is Host.EmailPairingChanged. While disabled it does
// nothing: the setting goes on every connect.
func (r *Remote) EmailPairingChanged() {
	if h := r.running(); h != nil {
		h.EmailPairingChanged()
	}
}

// connected is the running host while its control connection is up.
func (r *Remote) connected() *Host {
	h := r.running()
	if h == nil {
		return nil
	}
	if up, _ := h.Status(); !up {
		return nil
	}
	return h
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
		defer guard.Recover("the relay connection")
		_ = host.Run(ctx) // why it ended is in its Status
		close(done)
		if ctx.Err() == nil && host.refusedAfterWorking() {
			r.reregister(host)
		}
	}()
	return nil
}

// reregister registers this machine again after the relay refused host's
// credential, which had worked: the relay revoked it, as it does to every
// desktop after it is restored from a backup. It is what turning remote
// access off and on does, done once for the refusal. The identity and the
// device list stay, so paired devices reach the machine again once it is
// back. A relay that wants a verified email waits for the person, as Status
// shows; one that cannot be reached is tried again after reregisterDelays; one
// that refuses the registration is left for the person to retry. So is a
// refusal within reregisterQuiet of the last credential got here: a relay
// that revokes each one it gives would otherwise have the desktop register
// over and over, as fast as the network allows.
func (r *Remote) reregister(host *Host) {
	r.mu.Lock()
	recent := !r.reregistered.IsZero() && r.now().Sub(r.reregistered) < reregisterQuiet
	r.mu.Unlock()
	if recent {
		host.cfg.Log.Print("tunnel: the relay refused the credential this machine registered for by itself; turn remote access off and on to register again")
		return
	}
	host.cfg.Log.Print("tunnel: the relay no longer accepts this machine's credential; registering again")
	for attempt := 0; ; attempt++ {
		if attempt > 0 && !r.pauseBeforeRegistering(attempt-1) {
			return
		}
		if !r.registerAgain(host) {
			return
		}
	}
}

// pauseBeforeRegistering waits out the nth delay, and reports false if the
// host stopped meanwhile.
func (r *Remote) pauseBeforeRegistering(n int) bool {
	d := reregisterDelays[min(n, len(reregisterDelays)-1)]
	r.mu.Lock()
	parent := r.parent
	r.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-parent.Done():
		return false
	}
}

// registerAgain makes one attempt for reregister, unless remote access was
// turned off or started again since host was refused, and reports whether it
// is worth another after a wait.
func (r *Remote) registerAgain(host *Host) (again bool) {
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	set, current, parent := r.set, r.host == host && r.set.Enabled, r.parent
	r.mu.Unlock()
	if !current {
		return false
	}
	set.Credential = ""
	cred, err := r.credential(parent, set, EnableOptions{})
	switch {
	case err != nil:
		host.cfg.Log.Printf("tunnel: registering again: %v", err)
		return worthRetrying(err)
	case cred == "":
		// Waiting on the person's email; awaitEmail finishes it.
		return false
	}
	set.Credential = cred
	if err := r.save(set); err != nil {
		host.cfg.Log.Printf("tunnel: saving the new credential: %v", err)
		return false
	}
	r.mu.Lock()
	r.reregistered = r.now()
	r.mu.Unlock()
	r.halt()
	if err := r.run(set); err != nil {
		host.cfg.Log.Printf("tunnel: starting again: %v", err)
	}
	return false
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
	if err := statefile.Save(filepath.Join(r.cfg.StateDir, remoteFile), set); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.set = set
	return nil
}

const accountTimeout = 5 * time.Second

// reregisterDelays are the waits before each attempt to register again after
// the relay refused a working credential, when the one before could not reach
// the relay. The last repeats.
var reregisterDelays = []time.Duration{30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}

// reregisterQuiet is how long after reregister got a credential a refusal of
// it is left for the person instead of registering again.
const reregisterQuiet = time.Hour
