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
)

const maxRendezvous = 10 * time.Minute

// RoutesChanged has the route set sent again, without waiting. A set that
// cannot be sent is retried, and goes anyway on the next connect.
func (h *Host) RoutesChanged() {
	select {
	case h.dirty <- struct{}{}:
	default:
	}
}

// SyncRoutes sends the whole route set now (section 8.4) and waits for the
// relay's answer. It calls Config.Routes, so it must not be called while
// holding a lock that Routes takes.
func (h *Host) SyncRoutes(ctx context.Context) error {
	h.routes.Lock()
	defer h.routes.Unlock()
	_, err := h.putRoutes(ctx, h.cfg.Routes())
	return err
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
		return errors.New("tunnel: a rendezvous lasts at most 10 minutes")
	}
	_, err := h.call(ctx, http.MethodPut, "host/rendezvous", map[string]any{
		"hash": hash, "ttlSeconds": max(1, int(ttl/time.Second)),
	})
	return err
}

// CloseRendezvous closes the rendezvous, if one is open.
func (h *Host) CloseRendezvous(ctx context.Context) error {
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
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, h.base.String()+path, r)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+h.cfg.Credential)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 2 {
		return 0, nil
	}
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&e)
	return after(resp), fmt.Errorf("tunnel: %s %s: the relay answered %d %q", method, path, resp.StatusCode, e.Error.Code)
}

// after is a 429's Retry-After, at most five minutes.
func after(resp *http.Response) time.Duration {
	n, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || n <= 0 {
		return 0
	}
	return min(time.Duration(min(n, 300))*time.Second, 5*time.Minute)
}
