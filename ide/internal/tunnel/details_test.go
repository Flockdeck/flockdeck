package tunnel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/account"
)

// A local relay answers the account call with the host's credential, and the
// host passes on only what it knows the shape of. It asks nothing else: pairing
// by email and single sign-on served only the browsers the relay paired.
func TestAccountFromALocalRelay(t *testing.T) {
	var asked []string
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer cred" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/host/account":
			io.WriteString(w, `{"desktops":2,"devices":3,"subscribed":true,"email":"j***@example.com","plan":{"name":"Pro"},"card":"4242"}`)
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
	want := account.Info{Email: "j***@example.com", Plan: "Pro", Subscribed: true, Desktops: 2}
	if got != want {
		t.Errorf("got %+v", got)
	}
	if strings.Join(asked, ",") != "GET /api/v1/host/account" {
		t.Errorf("asked %v", asked)
	}
}
