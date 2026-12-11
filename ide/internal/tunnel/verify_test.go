package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// verifiedRemote is a Remote with no credential, pointed at a fake relay that
// wants a verified email.
func verifiedRemote(t *testing.T, change func(*relay)) (*Remote, *relay, string) {
	t.Helper()
	old := verifyPollInterval
	verifyPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { verifyPollInterval = old })
	f := newFixture(t, nil)
	f.relay.needVerified = true
	if change != nil {
		change(f.relay)
	}
	cfg := f.cfg
	cfg.StateDir = t.TempDir()
	cfg.RelayURL, cfg.Credential = "", ""
	r := NewRemote(cfg, "build-01")
	t.Cleanup(r.Close)
	return r, f.relay, cfg.StateDir
}

func TestVerifiedEmailRegistration(t *testing.T) {
	r, rel, dir := verifiedRemote(t, nil)
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	st := r.Status()
	if st.Verify == nil || st.Verify.MatchCode != "ABCD-1234" || !strings.HasSuffix(st.Verify.URL, "/auth/verify#"+pollCode) || st.Enabled {
		t.Fatalf("%+v %+v", st, st.Verify)
	}
	rel.mu.Lock()
	registered := rel.registered
	rel.mu.Unlock()
	if registered != 0 {
		t.Fatal("registered before the email was verified")
	}
	if _, err := os.Stat(filepath.Join(dir, remoteFile)); err == nil {
		t.Fatal("saved before the email was verified")
	}
	// Enabling again while it waits changes nothing.
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	rel.mu.Lock()
	rel.verified = true
	rel.mu.Unlock()
	eventually(t, "registration", func() bool { return r.Status().Enabled && r.Status().Verify == nil })
	rel.mu.Lock()
	defer rel.mu.Unlock()
	if rel.registered != 1 || rel.starts != 1 || rel.sawCode != pollCode {
		t.Fatalf("registered %d, started %d, code %q", rel.registered, rel.starts, rel.sawCode)
	}
	saved, err := os.ReadFile(filepath.Join(dir, remoteFile))
	if err != nil || strings.Contains(string(saved), pollCode) || !strings.Contains(string(saved), credential) {
		t.Fatalf("%s %v", saved, err)
	}
}

func TestVerifiedEmailCancel(t *testing.T) {
	r, rel, dir := verifiedRemote(t, nil)
	ctx := context.Background()
	if _, err := r.Enable(ctx, EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	if err := r.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if st := r.Status(); st.Verify != nil || st.Enabled {
		t.Fatalf("%+v", st)
	}
	rel.mu.Lock()
	rel.verified = true
	rel.mu.Unlock()
	time.Sleep(60 * time.Millisecond)
	rel.mu.Lock()
	defer rel.mu.Unlock()
	if rel.registered != 0 {
		t.Fatal("registered after the person cancelled")
	}
	if b, err := os.ReadFile(filepath.Join(dir, remoteFile)); err == nil && strings.Contains(string(b), credential) {
		t.Fatalf("kept a credential: %s", b)
	}
}

func TestVerifiedEmailExpires(t *testing.T) {
	r, rel, _ := verifiedRemote(t, func(rel *relay) { rel.startTTL = 40 * time.Millisecond })
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "expiry", func() bool { return r.Status().Verify == nil })
	if st := r.Status(); st.Enabled || !strings.Contains(st.Error, "expired") {
		t.Fatalf("%+v", st)
	}
	// Starting again clears it.
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	if st := r.Status(); st.Error != "" || st.Verify == nil {
		t.Fatalf("%+v", st)
	}
}

func TestVerifiedEmailRegistrationGone(t *testing.T) {
	r, rel, _ := verifiedRemote(t, func(rel *relay) { rel.pollStatus = http.StatusNotFound })
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end of the wait", func() bool { return r.Status().Verify == nil })
	if st := r.Status(); !strings.Contains(st.Error, "no longer has this registration") {
		t.Fatalf("%+v", st)
	}
}

func TestVerifiedEmailStartRefused(t *testing.T) {
	r, rel, _ := verifiedRemote(t, func(rel *relay) { rel.startStatus = http.StatusTooManyRequests })
	_, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL})
	if err == nil || !strings.Contains(err.Error(), "slow down, said the relay") || r.Status().Verify != nil {
		t.Fatal(err, r.Status())
	}
}

// A join code is the account's own permission: no email is asked for.
func TestJoinCodeSkipsVerification(t *testing.T) {
	r, rel, _ := verifiedRemote(t, nil)
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL, Join: "a-join-code"}); err != nil {
		t.Fatal(err)
	}
	rel.mu.Lock()
	defer rel.mu.Unlock()
	if rel.starts != 0 || rel.registered != 1 {
		t.Fatalf("started %d, registered %d", rel.starts, rel.registered)
	}
}

// A relay that does not ask for one answers the start with 404 and the host
// registers as before.
func TestNoVerificationNeeded(t *testing.T) {
	r, rel, _ := verifiedRemote(t, func(rel *relay) { rel.needVerified = false })
	if _, err := r.Enable(context.Background(), EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	if st := r.Status(); !st.Enabled || st.Verify != nil {
		t.Fatalf("%+v", st)
	}
}

func TestMatchCodeShown(t *testing.T) {
	for in, want := range map[string]string{"ABCD1234": "ABCD-1234", "abcd-1234": "", "ABCD-1234": "ABCD-1234", "ABC": "", "ABCD123\x1b[": "", "": ""} {
		if got := formatMatchCode(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The relay refusing the credential on an account call is the same fact as the
// tunnel being refused.
func TestAccountCallsSayWhenTheCredentialIsRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	f := newFixture(t, nil)
	cfg := f.cfg
	cfg.StateDir = t.TempDir()
	saved := `{"enabled":true,"relay":"` + srv.URL + `","credential":"old"}`
	if err := os.WriteFile(filepath.Join(cfg.StateDir, remoteFile), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRemote(cfg, "build-01")
	if _, err := r.Details(context.Background()); !errors.Is(err, ErrCredential) {
		t.Fatal("details:", err)
	}
	if _, err := r.Account(context.Background()); !errors.Is(err, ErrCredential) {
		t.Fatal("account:", err)
	}
}

// A registration waiting on an email at a new relay leaves the saved relay
// and credential together: turning remote access off meanwhile must not save
// the new relay beside the old relay's credential, and turning it on again
// with no relay named goes on waiting.
func TestVerifiedEmailKeepsOldRelayWithItsCredential(t *testing.T) {
	r, rel, dir := verifiedRemote(t, nil)
	const oldRelay, oldCred = "https://old-relay.example", "old-credential"
	r.set = settings{Relay: oldRelay, Credential: oldCred}
	ctx := context.Background()
	if _, err := r.Enable(ctx, EnableOptions{Relay: rel.srv.URL}); err != nil {
		t.Fatal(err)
	}
	if st := r.Status(); st.Verify == nil || st.Relay != rel.srv.URL {
		t.Fatalf("%+v", st)
	}
	// No relay named: the wait goes on, and nothing runs on the old relay.
	if _, err := r.Enable(ctx, EnableOptions{}); err != nil {
		t.Fatal(err)
	}
	if st := r.Status(); st.Verify == nil || st.Enabled || r.running() != nil {
		t.Fatalf("%+v", st)
	}
	if err := r.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	var saved settings
	b, err := os.ReadFile(filepath.Join(dir, remoteFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Relay != oldRelay || saved.Credential != oldCred || saved.Enabled {
		t.Fatalf("saved %+v", saved)
	}
}

// The page the relay names is opened in the user's browser, so only a
// whole https page (or http on this computer, for tests) is taken: no
// javascript:, no user info, no control characters, and no page at all
// without a poll code.
func TestTheVerifyPageMustBeAPlainHTTPSPage(t *testing.T) {
	var verifyURL, code string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "verifyUrl": verifyURL,
			"expiresAt": time.Now().Add(time.Minute)})
	}))
	defer srv.Close()
	ask := func(u, c string) error {
		verifyURL, code = u, c
		_, _, err := startVerification(context.Background(), srv.URL)
		return err
	}
	for _, bad := range []string{
		"javascript:alert(1)",
		"https://user:pw@relay.example/verify",
		"http://relay.example/verify",
		"https://relay.example/verify\nX",
		"https://relay.example/verify\x7f",
		"https://relay.example/a b",
		"https://relay.example/\u202everify",
		"https:///verify",
		"/verify",
		"",
	} {
		if err := ask(bad, "POLLCODE"); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if err := ask("https://relay.example/verify#x", ""); err == nil {
		t.Error("a page with no poll code was taken")
	}
	for _, good := range []string{"https://relay.example/verify#x", "http://127.0.0.1:8080/verify"} {
		if err := ask(good, "POLLCODE"); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}
