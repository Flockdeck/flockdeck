package tunnel

// Getting a host credential from the relay: registering, and waiting for an
// email address to be verified.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jmwri/flockdeck/internal/guard"
)

// credential registers with set.Relay. It is empty, with no error, while the
// relay waits for an email to be verified; the rest then happens by itself. The
// caller holds op.
func (r *Remote) credential(ctx context.Context, set settings, o EnableOptions) (string, error) {
	// A join code is the account's own permission and needs no email.
	if o.Join == "" {
		if r.waiting(set.Relay) {
			return "", nil
		}
		start, ttl, err := startVerification(ctx, set.Relay)
		if err != nil {
			return "", err
		}
		if start != nil {
			r.awaitEmail(set, start, ttl, o.Invite)
			return "", nil
		}
	}
	return register(ctx, set.Relay, r.name, o.Join, o.Invite, "")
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
	resp, err := send(ctx, noRedirect, http.MethodPost, relayURL+"/api/v1/hosts", "", fields)
	if err != nil {
		return "", fmt.Errorf("registering with the relay: %w", err)
	}
	defer resp.Body.Close()
	var answer struct {
		Token string `json:"token"`
		Error string `json:"error"`
	}
	derr := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&answer)
	if resp.StatusCode != http.StatusCreated {
		return "", &refusedRegistration{resp.StatusCode, fmt.Sprintf("the relay would not register this machine (%d): %s", resp.StatusCode, printable(answer.Error))}
	}
	if derr != nil || answer.Token == "" {
		return "", errors.New("the relay registered this desktop but sent no credential")
	}
	return answer.Token, nil
}

// refusedRegistration is the relay answering a registration, or the start of
// one, with an error status.
type refusedRegistration struct {
	status int
	msg    string
}

func (e *refusedRegistration) Error() string { return e.msg }

// worthRetrying reports whether a registration that failed with err may
// succeed if asked for again later, unchanged: the relay could not be reached,
// was busy or limited it, or failed itself. Any other refusal needs the person.
func worthRetrying(err error) bool {
	var r *refusedRegistration
	if !errors.As(err, &r) {
		return true
	}
	return r.status == http.StatusTooManyRequests || r.status >= 500
}

// waiting is whether a registration to relayURL already waits on an email.
func (r *Remote) waiting(relayURL string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending != nil && r.pending.relay == relayURL
}

// cancelWait ends a registration waiting on an email. The caller holds op.
func (r *Remote) cancelWait() {
	r.mu.Lock()
	w := r.pending
	r.pending, r.verifyErr = nil, nil
	r.mu.Unlock()
	if w != nil {
		w.cancel()
	}
}

// awaitEmail starts waiting for the email of a registration the relay has started,
// and registers once it is verified. Until then nothing is saved: a host that
// restarts, or is told to disable, starts over. The caller holds op.
func (r *Remote) awaitEmail(set settings, s *started, ttl time.Duration, invite string) {
	r.cancelWait()
	r.mu.Lock()
	parent := r.parent
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, ttl)
	w := &pending{Verify: Verify{URL: s.VerifyURL, MatchCode: formatMatchCode(s.MatchCode), Expires: time.Now().Add(ttl)}, relay: set.Relay, cancel: cancel}
	// r.set keeps the relay its credential is for until the new one is
	// saved: a Disable meanwhile saves r.set, and the account calls send
	// its credential to its relay.
	r.mu.Lock()
	r.pending = w
	r.mu.Unlock()
	r.waits.Add(1)
	go func() {
		defer guard.Recover("waiting for an email to be verified")
		defer r.waits.Done()
		defer cancel()
		err := awaitVerified(ctx, set.Relay, s.Code)
		if errors.Is(err, context.DeadlineExceeded) {
			err = errExpired
		}
		r.op.Lock()
		defer r.op.Unlock()
		r.mu.Lock()
		current := r.pending == w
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
					r.pending = nil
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
		r.pending, r.verifyErr = nil, err
		r.mu.Unlock()
	}()
}
