package tunnel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAPIBaseRefusals(t *testing.T) {
	for relay, ok := range map[string]bool{
		"https://relay.example":                true,
		"https://relay.example/":               true,
		"https://relay.example:8443":           true,
		"http://127.0.0.1:8080":                true,
		"http://localhost:8080":                true,
		"http://[::1]:8080":                    true,
		"http://relay.example":                 false,
		"http://127.0.0.1.evil.example:80":     false,
		"http://localhost.evil.example:80":     false,
		"http://10.0.0.5":                      false,
		"ftp://relay.example":                  false,
		"ws://127.0.0.1:1":                     false,
		"relay.example":                        false,
		"//relay.example":                      false,
		"":                                     false,
		"https://":                             false,
		"https://user:pw@relay.example":        false,
		"https://user@relay.example":           false,
		"https://relay.example/path":           false,
		"https://relay.example/api/v1/":        false,
		"https://relay.example?x=1":            false,
		"https://relay.example/?x=1":           false,
		"https://relay.example#frag":           false,
		"https://relay.example\\@evil.example": false,
		"https://relay.example\n":              false,
	} {
		base, err := apiBase(relay)
		if (err == nil) != ok {
			t.Errorf("apiBase(%q) = %v, %v; want ok=%v", relay, base, err, ok)
		}
		if err == nil && (base.User != nil || base.RawQuery != "" || base.Host == "") {
			t.Errorf("apiBase(%q) = %v", relay, base)
		}
	}
}

func TestValidTunnelID(t *testing.T) {
	for id, ok := range map[string]bool{
		"abc-DEF_123":            true,
		strings.Repeat("a", 128): true,
		strings.Repeat("a", 129): false,
		"":                       false,
		"../x":                   false,
		"a/b":                    false,
		"a?b=c":                  false,
		"a#b":                    false,
		"a%2fb":                  false,
		"a b":                    false,
		"a\nb":                   false,
		"a\x00b":                 false,
		"a.b":                    false,
		"é":                      false,
		"a\\b":                   false,
	} {
		if got := validTunnelID(id); got != ok {
			t.Errorf("validTunnelID(%q) = %v, want %v", id, got, ok)
		}
	}
}

// The account calls carry the credential. They must not go to a relay that was
// not chosen, follow a redirect, or echo the credential or control characters.
func TestAccountCallKeepsTheCredential(t *testing.T) {
	const cred = "cred-secret-123"
	ctx := context.Background()

	t.Run("not registered", func(t *testing.T) {
		r := &Remote{}
		if _, err := r.Details(ctx); !errors.Is(err, ErrNotRegistered) {
			t.Fatal(err)
		}
	})

	t.Run("plain http to another host", func(t *testing.T) {
		r := &Remote{set: settings{Relay: "http://relay.example", Credential: cred}}
		_, err := r.Details(ctx)
		if err == nil || errors.Is(err, ErrNotRegistered) || strings.Contains(err.Error(), cred) {
			t.Fatal(err)
		}
	})

	t.Run("redirect is not followed", func(t *testing.T) {
		var leaked atomic.Int32
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			leaked.Add(1)
		}))
		defer other.Close()
		relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			http.Redirect(w, req, other.URL+req.URL.Path, http.StatusTemporaryRedirect)
		}))
		defer relay.Close()
		r := &Remote{set: settings{Relay: relay.URL, Credential: cred}}
		if _, err := r.Details(ctx); err == nil || strings.Contains(err.Error(), cred) {
			t.Fatal(err)
		}
		if err := r.SetEmailPairing(ctx, "open"); err == nil {
			t.Fatal("a redirected PUT counted as done")
		}
		if leaked.Load() != 0 {
			t.Fatal("the redirect target was called")
		}
	})

	t.Run("401 is a refused credential", func(t *testing.T) {
		relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer relay.Close()
		r := &Remote{set: settings{Relay: relay.URL, Credential: cred}}
		if _, err := r.Details(ctx); !errors.Is(err, ErrCredential) {
			t.Fatal(err)
		}
	})

	t.Run("relay text is cleaned and the credential sent as a bearer only", func(t *testing.T) {
		var auth atomic.Value
		relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			auth.Store(req.Header.Get("Authorization"))
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"bad\u001b[31m red\u0007 ` + strings.Repeat("x", 1000) + `"}`))
		}))
		defer relay.Close()
		r := &Remote{set: settings{Relay: relay.URL, Credential: cred}}
		_, err := r.Details(ctx)
		if err == nil {
			t.Fatal("no error")
		}
		if strings.ContainsAny(err.Error(), "\x1b\x07") || len(err.Error()) > 400 || strings.Contains(err.Error(), cred) {
			t.Fatalf("%q", err)
		}
		if auth.Load() != "Bearer "+cred {
			t.Fatalf("Authorization %q", auth.Load())
		}
	})

	t.Run("answers are cleaned", func(t *testing.T) {
		relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/api/v1/host/account" {
				_, _ = w.Write([]byte(`{"email":"a@b.test\u001b]0;x\u0007","subscribed":true,"plan":{"name":"Pro\nplan"}}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer relay.Close()
		r := &Remote{set: settings{Relay: relay.URL, Credential: cred}}
		info, err := r.Details(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(info.Email+info.Plan, "\x1b\x07\n") || !info.Subscribed {
			t.Fatalf("%+v", info)
		}
	})
}
