package api

import (
	"bytes"
	"context"
	"net/http"
	"os"

	"github.com/jmwri/flockdeck/ide/internal/id"
)

// What a session's helper commands (`flockdeck hook`, `flockdeck statusline`,
// `flockdeck mcp`) inherit from the session, and the header that carries the
// launch back to the host.
const (
	EnvHelperToken = "FLOCKDECK_HOOK_TOKEN"
	EnvLaunch      = "FLOCKDECK_LAUNCH"
	LaunchHeader   = "Flockdeck-Launch"
)

// HostTarget is where a helper command sends to the host: the session's URL on
// the host's loopback endpoint, with the launch's credentials from the
// environment.
type HostTarget struct {
	url, token, launch string
}

// ToHost is the target for session at endpoint. ok is false when the session
// is not an id, or the endpoint is not on this computer: the token must not
// leave it, and the session goes into the URL's query as it is.
func ToHost(endpoint, session string) (t HostTarget, ok bool) {
	if !id.Valid(session) || !LoopbackEndpoint(endpoint) {
		return HostTarget{}, false
	}
	return HostTarget{url: endpoint + "?session=" + session, token: os.Getenv(EnvHelperToken), launch: os.Getenv(EnvLaunch)}, true
}

// HasToken reports whether the environment gave the helper a token.
func (t HostTarget) HasToken() bool { return t.token != "" }

// Post sends body to the host at query, which is added to the target's URL.
// The caller closes the response's body.
func (t HostTarget) Post(ctx context.Context, query string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url+query, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+t.token)
	req.Header.Set(LaunchHeader, t.launch)
	// No proxy: the token must not leave this computer.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	return client.Do(req)
}
