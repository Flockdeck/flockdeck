// Package httpprobe asks a provider's server over HTTP whether it answers and
// which models it lists.
package httpprobe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/provider"
)

const (
	// timeout is short: a session start waits on it.
	timeout   = 3 * time.Second
	maxBody   = 1 << 20
	maxModels = 500
)

// Probe is a provider.Probe over HTTP. It follows no redirect, so the token
// goes only to the address the user gave.
type Probe struct{ client *http.Client }

// New returns a Probe.
func New() Probe {
	return Probe{client: &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (p Probe) get(ctx context.Context, url, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("anthropic-version", "2023-06-01")
	res, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		res.Body.Close()
		return nil, provider.ErrTokenRefused
	}
	return res, nil
}

// Reach is nil when url answers with anything but a server error. A server
// without a models list still answers, with 404.
func (p Probe) Reach(ctx context.Context, url, token string) error {
	res, err := p.get(ctx, url, token)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 {
		return fmt.Errorf("the server answered %s", res.Status)
	}
	return nil
}

// Models reads the list at url, in either form: data[].id, as the Messages
// API and OpenAI-style servers give it, or models[].name, as Ollama's
// /api/tags does.
func (p Probe) Models(ctx context.Context, url, token string) ([]string, error) {
	res, err := p.get(ctx, url, token)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %s", res.Status)
	}
	var list struct {
		Data   []struct{ ID string }   `json:"data"`
		Models []struct{ Name string } `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&list); err != nil {
		return nil, fmt.Errorf("the server's model list could not be read")
	}
	models := []string{}
	for _, m := range list.Data {
		models = append(models, m.ID)
	}
	for _, m := range list.Models {
		models = append(models, m.Name)
	}
	models = slices.DeleteFunc(models, func(m string) bool { return !provider.ValidModel(m) || m == "" })
	slices.Sort(models)
	models = slices.Compact(models)
	if len(models) > maxModels {
		models = models[:maxModels]
	}
	return models, nil
}
