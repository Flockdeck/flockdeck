package account

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/internal/tunnel"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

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
	r := tunnel.NewRemote(tunnel.Config{StateDir: dir}, "build-01")
	got, err := r.Details(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := tunnel.AccountInfo{Email: "j***@example.com", Plan: "Pro", Subscribed: true, Desktops: 2, Devices: 3, SignIn: "Example", EmailPairing: "off"}
	if got != want {
		t.Errorf("got %+v", got)
	}
	err = r.SetEmailPairing(context.Background(), "link")
	if err == nil || err.Error() != "the relay said: the account has no address[2J" || put != `{"mode":"link"}` {
		t.Errorf("error %v, sent %q", err, put)
	}
}

type fake struct {
	Tunnel
	enabled  string
	join     string
	disabled chan struct{}
}

func (f *fake) Status() trust.RemoteStatus {
	return trust.RemoteStatus{Enabled: true, Relay: "https://one"}
}
func (f *fake) Enable(_ context.Context, o trust.EnableOptions) (string, error) {
	f.enabled, f.join = o.Relay, o.Join+"/"+o.Invite
	return "", nil
}
func (f *fake) Disable(context.Context) error {
	close(f.disabled)
	return nil
}
func (f *fake) Retry() {}

func (f *fake) Details(context.Context) (tunnel.AccountInfo, error) {
	return tunnel.AccountInfo{}, tunnel.ErrNotRegistered
}

func TestOnlyTheMachineTurnsRemoteOn(t *testing.T) {
	replyFirst = time.Millisecond
	f := &fake{disabled: make(chan struct{})}
	local := false
	var recorded []string
	h := handlers(Options{
		Tunnel: f, Local: func(context.Context) bool { return local },
		Record: func(_ context.Context, action, _ string) { recorded = append(recorded, action) },
		Log:    log.New(io.Discard, "", 0),
	})
	ctx := context.Background()
	if _, err := h.set(ctx, nil, proto.RemoteSetParams{Enabled: true, Relay: "https://other"}); err == nil || f.enabled != "" {
		t.Fatal("a device pointed the host at another relay", err)
	}
	if _, err := h.emailPairing(ctx, nil, proto.EmailPairingParams{Mode: "link"}); err == nil {
		t.Fatal("a device turned pairing by email on")
	}
	st, err := h.set(ctx, nil, proto.RemoteSetParams{})
	if err != nil || st.Enabled {
		t.Fatal(st, err)
	}
	select {
	case <-f.disabled:
	case <-time.After(5 * time.Second):
		t.Fatal("remote access stayed on")
	}
	local = true
	if _, err := h.set(ctx, nil, proto.RemoteSetParams{Enabled: true, Relay: "https://other", Join: "j1", Invite: "i1"}); err != nil || f.enabled != "https://other" || f.join != "j1/i1" {
		t.Fatal(err)
	}
	if strings.Join(recorded, ",") != "remote off,remote on" {
		t.Errorf("recorded %v", recorded)
	}
}
