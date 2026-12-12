package tunnel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/statefile"
)

func TestPingMeasuresTheRelayAndItsClock(t *testing.T) {
	relayTime := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		auth = r.Header.Get("Authorization")
		w.Header().Set("Date", relayTime.Format(http.TimeFormat))
	}))
	defer srv.Close()
	// This clock reads 90 seconds behind the relay's, and the request takes 2.
	clock := []time.Time{relayTime.Add(-91 * time.Second), relayTime.Add(-89 * time.Second)}
	now := func() time.Time { t := clock[0]; clock = clock[1:]; return t }
	took, skew, err := Ping(context.Background(), srv.URL+"/", now)
	if err != nil {
		t.Fatal(err)
	}
	if took != 2*time.Second || skew != 90*time.Second {
		t.Fatalf("took %s, skew %s; want 2s and 90s", took, skew)
	}
	if auth != "" {
		t.Fatalf("the ping sent a credential: %q", auth)
	}
}

func TestPingFailsWhenTheRelayDoesNotAnswerWell(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	if _, _, err := Ping(context.Background(), srv.URL, time.Now); err == nil {
		t.Fatal("a relay that answered 503 was reachable")
	}
	srv.Close()
	if _, _, err := Ping(context.Background(), srv.URL, time.Now); err == nil {
		t.Fatal("a closed relay was reachable")
	}
}

func TestSavedReadsTheRemoteSetting(t *testing.T) {
	dir := t.TempDir()
	if on, relay, err := Saved(dir); err != nil || on || relay != DefaultRelay {
		t.Fatalf("with no remote.json: %v %q %v", on, relay, err)
	}
	if err := statefile.Save(filepath.Join(dir, remoteFile), settings{Enabled: true, Relay: "https://relay.example", Credential: "secret"}); err != nil {
		t.Fatal(err)
	}
	if on, relay, err := Saved(dir); err != nil || !on || relay != "https://relay.example" {
		t.Fatalf("Saved() = %v %q %v", on, relay, err)
	}
	if err := os.WriteFile(filepath.Join(dir, remoteFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Saved(dir); err == nil {
		t.Fatal("a damaged remote.json was read")
	}
}
