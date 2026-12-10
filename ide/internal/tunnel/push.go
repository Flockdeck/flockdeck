package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// The relay's two push calls (section 8.8). Neither carries anything about the
// host: a push names an endpoint and has no content.

// PushKey is the relay's VAPID public key, empty when no pushes can be sent:
// remote access is off, or the relay has none.
func (r *Remote) PushKey(ctx context.Context) (string, error) {
	h := r.running()
	if h == nil {
		return "", nil
	}
	var out struct {
		VAPIDPublicKey string `json:"vapidPublicKey"`
	}
	status, err := h.pushCall(ctx, http.MethodGet, nil, &out)
	if status == http.StatusNotFound {
		return "", nil
	}
	return out.VAPIDPublicKey, err
}

// Push has the relay post one empty notification. gone says the subscription
// no longer exists.
func (r *Remote) Push(ctx context.Context, endpoint string) (gone bool, err error) {
	h := r.running()
	if h == nil {
		return false, ErrDisabled
	}
	var out struct {
		Gone bool `json:"gone"`
	}
	_, err = h.pushCall(ctx, http.MethodPost, map[string]string{"endpoint": endpoint}, &out)
	return out.Gone, err
}

// retryable is a push that may go through if it is sent again later: the
// relay could not be reached, was busy, or its push service was.
type retryable struct{ error }

func (retryable) Temporary() bool { return true }

func (e retryable) Unwrap() error { return e.error }

// pushRefusal says why the relay did not send a push, in words for the device
// that asked: the push test shows this error as it is.
func pushRefusal(status int) error {
	switch status {
	case http.StatusBadRequest:
		return errors.New("the relay does not send to this browser's push service; turn push off and on again on that device")
	case http.StatusForbidden:
		return errors.New("push notifications are not part of this account's plan")
	case http.StatusNotFound:
		return errors.New("the relay does not send push notifications")
	case http.StatusBadGateway:
		return errors.New("the push service did not take the notification; try again later")
	}
	return fmt.Errorf("the relay could not send the notification (status %d); try again later", status)
}

// pushCall is call with an answer to read. Its error never holds the
// credential or the endpoint.
func (h *Host) pushCall(ctx context.Context, method string, body, into any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	resp, err := send(ctx, h.client, method, h.base.String()+"host/push", h.cfg.Credential, body)
	if err != nil {
		return 0, retryable{errors.New("the relay could not be reached; check this computer's connection and try again")}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		err := pushRefusal(resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode/100 == 5 {
			err = retryable{err}
		}
		return resp.StatusCode, err
	}
	return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(into)
}
