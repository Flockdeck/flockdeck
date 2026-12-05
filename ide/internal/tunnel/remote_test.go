package tunnel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestEnableAndDisable(t *testing.T) {
	f := newFixture(t, nil)
	cfg := f.cfg
	cfg.StateDir = t.TempDir()
	cfg.RelayURL, cfg.Credential = "", ""
	r := NewRemote(cfg, "build-01")
	t.Cleanup(r.Close)
	ctx := context.Background()
	if err := r.Start(ctx); err != nil || r.Status().Enabled {
		t.Fatal("enabled before it was asked", err)
	}
	if err := r.OpenRendezvous(ctx, hashOf("x"), time.Minute); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	if _, err := r.Enable(ctx, EnableOptions{Relay: "http://relay.example"}); err == nil {
		t.Fatal("enabled over plain http")
	}

	for range 2 {
		if _, err := r.Enable(ctx, EnableOptions{Relay: f.relay.srv.URL}); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "connected", func() bool { return r.Status().Connected })
	eventually(t, "the routes", f.relay.with(func() bool { return len(f.relay.routes) == 1 }))
	f.relay.mu.Lock()
	registered, controls := f.relay.registered, f.relay.controls
	f.relay.mu.Unlock()
	if registered != 1 || controls != 1 {
		t.Fatal("enable twice was not a no-op", registered, controls)
	}
	id, err := secure.LoadHostIdentity(cfg.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	f.hostID = id
	c, _, err := f.dial(f.relay.connect(`"routeId":"r1"`), f.pair(proto.RoleOwner))
	if err != nil {
		t.Fatal(err)
	}

	// A restarted host carries on with the same identity and credential.
	r.Close()
	r = NewRemote(cfg, "build-01")
	t.Cleanup(r.Close)
	if err := r.Start(ctx); err != nil {
		t.Fatal(err)
	}
	eventually(t, "connected again", func() bool { return r.Status().Connected })

	if err := r.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if s := r.Status(); s.Enabled || s.Connected || s.Relay != f.relay.srv.URL {
		t.Fatalf("%+v", s)
	}
	if !f.relay.with(func() bool { return len(f.relay.routes) == 0 && f.relay.registered == 1 })() {
		t.Fatal("routes left, or registered again")
	}
}

func TestStartWithDamagedKeys(t *testing.T) {
	f := newFixture(t, nil)
	cfg := f.cfg
	seed := filepath.Join(cfg.StateDir, "identity", "ed25519.seed")
	if err := os.WriteFile(seed, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRemote(cfg, "build-01")
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: f.relay.srv.URL}); err == nil {
		t.Fatal("enabled with damaged keys")
	}
	if b, _ := os.ReadFile(seed); string(b) != "damaged" {
		t.Fatal("the key was replaced")
	}
	if f.relay.with(func() bool { return f.relay.registered != 0 })() {
		t.Fatal("registered anyway")
	}
}

func TestRegistrationRefused(t *testing.T) {
	f := newFixture(t, nil)
	f.relay.noRegister = "needs an invite\x1b[2J"
	r := NewRemote(f.cfg, "build-01")
	_, err := r.Enable(context.Background(), EnableOptions{Relay: f.relay.srv.URL})
	if err == nil || !strings.Contains(err.Error(), "needs an invite") || strings.Contains(err.Error(), "\x1b") {
		t.Fatalf("%q", err)
	}
	if r.Status().Enabled {
		t.Fatal("enabled")
	}
}
