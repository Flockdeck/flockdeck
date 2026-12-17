package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/internal/guard"
)

const maxRendezvous = 10 * time.Minute

// noRedirect is the client for relay requests: a redirect would take the
// credential somewhere that was not chosen.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// send makes one request to the relay. body goes as JSON when it is not nil,
// and bearer as the Authorization header when it is not empty. The caller
// bounds ctx and closes the response body.
func send(ctx context.Context, client *http.Client, method, url, bearer string, body any) (*http.Response, error) {
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, in)
	if err != nil {
		return nil, err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return client.Do(req)
}

// RoutesChanged has the route set sent again, without waiting. A set that
// cannot be sent is retried, and goes anyway on the next connect.
func (h *Host) RoutesChanged() {
	select {
	case h.dirty <- struct{}{}:
	default:
	}
}

// SetRoutes sends the set the caller has just made, and waits for the relay's
// answer. The set is then read again from Config.Routes and sent if needed, so
// a caller overtaken by a later change does not leave the old one in place.
func (h *Host) SetRoutes(ctx context.Context, routes []Route) error {
	h.routes.Lock()
	_, err := h.putRoutes(ctx, routes)
	h.routes.Unlock()
	h.RoutesChanged()
	return err
}

// RemoveRoutes withdraws every route and the rendezvous, for "remote disable".
// The device list is not touched.
func (h *Host) RemoveRoutes(ctx context.Context) error {
	h.routes.Lock()
	defer h.routes.Unlock()
	_, err := h.putRoutes(ctx, nil)
	return errors.Join(err, h.CloseRendezvous(ctx))
}

// OpenRendezvous opens the one pairing rendezvous of this host (section 8.3),
// replacing any other. hash is written as a route's is. It is called before the
// link is given out.
func (h *Host) OpenRendezvous(ctx context.Context, hash string, ttl time.Duration) error {
	if ttl <= 0 || ttl > maxRendezvous {
		return errors.New("a rendezvous lasts at most 10 minutes")
	}
	h.rendezvous.Lock()
	defer h.rendezvous.Unlock()
	return h.putRendezvous(ctx, hash, ttl)
}

// reopenRendezvous opens the open link's rendezvous again, for a relay that
// restarted while the link was out. The link is read under the lock, so a
// newer link's own call always lands last.
func (h *Host) reopenRendezvous(ctx context.Context) {
	defer guard.Recover("reopening the rendezvous")
	if h.cfg.Rendezvous == nil {
		return
	}
	h.rendezvous.Lock()
	defer h.rendezvous.Unlock()
	hash, expires, open := h.cfg.Rendezvous()
	ttl := min(expires.Sub(h.now()), maxRendezvous)
	if !open || ttl < time.Second {
		return
	}
	if err := h.putRendezvous(ctx, hash, ttl); err != nil && ctx.Err() == nil {
		h.cfg.Log.Printf("tunnel: opening the rendezvous again: %v", err)
	}
}

func (h *Host) putRendezvous(ctx context.Context, hash string, ttl time.Duration) error {
	_, err := h.call(ctx, http.MethodPut, "host/rendezvous", map[string]any{
		"hash": hash, "ttlSeconds": max(1, int(ttl/time.Second)),
	})
	return err
}

// CloseRendezvous closes the rendezvous, if one is open.
func (h *Host) CloseRendezvous(ctx context.Context) error {
	h.rendezvous.Lock()
	defer h.rendezvous.Unlock()
	_, err := h.call(ctx, http.MethodDelete, "host/rendezvous", nil)
	return err
}

func (h *Host) putRoutes(ctx context.Context, routes []Route) (time.Duration, error) {
	if routes == nil {
		routes = []Route{} // the relay refuses null
	}
	return h.call(ctx, http.MethodPut, "host/routes", map[string]any{"routes": routes})
}

// sendRoutes sends the set whenever it is marked changed.
func (h *Host) sendRoutes(ctx context.Context) {
	var backoff secure.Backoff
	for {
		select {
		case <-h.dirty:
		case <-ctx.Done():
			return
		}
		h.routes.Lock()
		retryAfter, err := h.putRoutes(ctx, h.cfg.Routes())
		h.routes.Unlock()
		if ctx.Err() == nil {
			h.routed(err)
		}
		if err == nil {
			backoff = secure.Backoff{}
			continue
		}
		if ctx.Err() != nil {
			return
		}
		h.cfg.Log.Printf("tunnel: sending the routes: %v", err)
		if !h.wait(ctx, max(backoff.Delay(), retryAfter)) {
			return
		}
		h.RoutesChanged()
	}
}

// call is one host call of section 8. Its error holds the relay's code and
// never the credential.
func (h *Host) call(ctx context.Context, method, path string, body any) (retryAfter time.Duration, _ error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	resp, err := send(ctx, h.client, method, h.base.String()+path, h.cfg.Credential, body)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 2 {
		return 0, nil
	}
	return retryAfterOf(resp), fmt.Errorf("%s %s: the relay answered %d %q", method, path, resp.StatusCode, relayCode(resp))
}

// relayCode is the code in a host-API error answer (section 8), or "".
func relayCode(resp *http.Response) string {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&e)
	return e.Error.Code
}

// retryAfterOf is a 429's Retry-After, at most five minutes.
func retryAfterOf(resp *http.Response) time.Duration {
	n, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(min(n, 300)) * time.Second
}
