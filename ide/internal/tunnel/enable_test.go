package tunnel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEnableWithAJoinCode(t *testing.T) {
	f := newFixture(t, nil)
	cfg := f.cfg
	cfg.StateDir = t.TempDir()
	cfg.RelayURL, cfg.Credential = "", ""
	r := NewRemote(cfg, "build-01")
	t.Cleanup(r.Close)
	ctx := context.Background()
	o := EnableOptions{Relay: f.relay.srv.URL, Join: "the-join-code", Invite: "the-invite", ClientOrigin: "https://app.example/"}
	note, err := r.Enable(ctx, o)
	if err != nil || note != "" {
		t.Fatal(note, err)
	}
	f.relay.mu.Lock()
	asked := f.relay.asked
	f.relay.mu.Unlock()
	for _, want := range []string{`"join":"the-join-code"`, `"invite":"the-invite"`, `"name":"build-01"`} {
		if !strings.Contains(asked, want) {
			t.Errorf("registration %s lacks %s", asked, want)
		}
	}
	saved, err := os.ReadFile(filepath.Join(cfg.StateDir, remoteFile))
	if err != nil || strings.Contains(string(saved), "the-join-code") || strings.Contains(string(saved), "the-invite") {
		t.Fatalf("a code was kept: %s %v", saved, err)
	}
	if got := r.Status().ClientOrigin; got != "https://app.example" {
		t.Fatal(got)
	}
	if who, err := r.Account(ctx); err != nil || who != "d***@example.com" {
		t.Fatal(who, err)
	}
	// Already registered: said, and nothing sent. A new origin is saved.
	note, err = r.Enable(ctx, EnableOptions{Join: "another", ClientOrigin: "https://other.example"})
	if err != nil || note == "" || r.Status().ClientOrigin != "https://other.example" || f.relay.registered != 1 {
		t.Fatal(note, err, r.Status())
	}
	for _, bad := range []string{"http://app.example", "https://app.example/path", "https://u@app.example", "app.example", "https://App.example"} {
		if _, err := r.Enable(ctx, EnableOptions{ClientOrigin: bad}); err == nil {
			t.Errorf("took %q", bad)
		}
	}
}

// A relay URL in remote.json that remote enable would have refused is not sent
// the credential by Account either.
func TestAccountChecksTheRelayURL(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	f := newFixture(t, nil)
	cfg := f.cfg
	cfg.StateDir = t.TempDir()
	saved := `{"enabled":true,"relay":"` + srv.URL + `/elsewhere?x=1","credential":"secret-credential"}`
	if err := os.WriteFile(filepath.Join(cfg.StateDir, remoteFile), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRemote(cfg, "build-01")
	if _, err := r.Account(context.Background()); err == nil || hits.Load() != 0 {
		t.Fatalf("asked %d times, err %v", hits.Load(), err)
	}
}
