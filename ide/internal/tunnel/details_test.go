package tunnel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/account"
)

// A local relay answers the account calls with the host's credential, and the
// host passes on only what it knows the shape of.
func TestAccountFromALocalRelay(t *testing.T) {
	var put string
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/config" && r.Header.Get("Authorization") != "Bearer cred" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/host/account":
			io.WriteString(w, `{"desktops":2,"devices":3,"subscribed":true,"email":"j***@example.com","plan":{"name":"Pro"},"card":"4242"}`)
		case "GET /api/v1/host/email-pairing":
			io.WriteString(w, `{"available":true,"mode":"off"}`)
		case "PUT /api/v1/host/email-pairing":
			b, _ := io.ReadAll(r.Body)
			put = string(b)
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":"the account has no address\u001b[2J"}`)
		case "GET /api/v1/config":
			io.WriteString(w, `{"signIn":{"provider":"Example"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer relay.Close()
	dir := t.TempDir()
	saved, _ := json.Marshal(map[string]any{"relay": relay.URL, "credential": "cred"})
	if err := os.WriteFile(filepath.Join(dir, "remote.json"), saved, 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRemote(Config{StateDir: dir}, "build-01")
	got, err := r.Details(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := account.Info{Email: "j***@example.com", Plan: "Pro", Subscribed: true, Desktops: 2, Devices: 3, SignIn: "Example", EmailPairing: "off"}
	if got != want {
		t.Errorf("got %+v", got)
	}
	err = r.SetEmailPairing(context.Background(), "link")
	if err == nil || err.Error() != "the relay said: the account has no address[2J" || put != `{"mode":"link"}` {
		t.Errorf("error %v, sent %q", err, put)
	}
}
