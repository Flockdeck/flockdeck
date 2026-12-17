package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/account"
)

// registered is a host whose remote.json names relay and credential cred.
func registered(t *testing.T, relay string) (*Remote, string) {
	t.Helper()
	dir := t.TempDir()
	saved, _ := json.Marshal(map[string]any{"relay": relay, "credential": "cred", "enabled": false})
	if err := os.WriteFile(filepath.Join(dir, "remote.json"), saved, 0o600); err != nil {
		t.Fatal(err)
	}
	return NewRemote(Config{StateDir: dir}, "build-01"), dir
}

// A desktop removed from another takes nothing it added with it. The relay
// cascades to everything unless the body is JSON naming none, so the body is
// pinned byte for byte, with its type.
func TestRemovingADesktopSendsNoCascade(t *testing.T) {
	var bodies, types []string
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cred" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "DELETE /api/v1/host/hosts/lab":
			bodies, types = append(bodies, string(b)), append(types, r.Header.Get("Content-Type"))
			w.WriteHeader(http.StatusNoContent)
		case "DELETE /api/v1/host/hosts/gone":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":"there is no such desktop"}`)
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer relay.Close()
	r, _ := registered(t, relay.URL)
	for _, cascade := range [][]string{{}, nil} {
		if err := r.RemoveDesktop(context.Background(), "lab", cascade); err != nil {
			t.Fatal(err)
		}
	}
	for i := range bodies {
		if bodies[i] != `{"cascade":[]}` || types[i] != "application/json" {
			t.Errorf("sent %q as %q", bodies[i], types[i])
		}
	}
	if len(bodies) != 2 {
		t.Fatal(bodies)
	}
	if err := r.RemoveDesktop(context.Background(), "gone", nil); !errors.Is(err, account.ErrNoSuchDesktop) {
		t.Errorf("a desktop the relay does not have: %v", err)
	}
}

// A desktop's name is made safe to print, and one whose id is not an id the
// relay makes, as a terminal's escape would be, is left out.
func TestDesktopsAndJoinCodeFromALocalRelay(t *testing.T) {
	var asked string
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/host/devices":
			io.WriteString(w, `{"hosts":[{"id":"me","name":"Desk","online":true,"self":true,"lastSeen":"2026-12-10T20:00:00Z"},`+
				`{"id":"lab","name":"Lab\u001b[2J","online":false,"lastSeen":"2026-12-01T09:00:00Z"},`+
				`{"id":"x\u001b]0;owned\u0007","name":"Odd"}],"devices":[{"id":"p"}]}`)
		case "POST /api/v1/host/pairings":
			b, _ := io.ReadAll(r.Body)
			asked = string(b)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"code":"ABCD-EFGH","url":"https://relay/pair#x","expiresAt":"2026-12-10T21:00:00Z"}`)
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer relay.Close()
	r, _ := registered(t, relay.URL)
	list, err := r.Desktops(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []account.Desktop{
		{ID: "me", Name: "Desk", Online: true, Self: true, LastSeen: time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)},
		{ID: "lab", Name: "Lab[2J", LastSeen: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)},
	}
	if len(list) != 2 || list[0] != want[0] || list[1] != want[1] {
		t.Fatalf("%+v", list)
	}
	code, expires, err := r.JoinCode(context.Background())
	if err != nil || code != "ABCD-EFGH" || !expires.Equal(time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)) || asked != `{"kind":"host"}` {
		t.Fatal(code, expires, err, asked)
	}
}

// savedCredential is the relay credential saved in dir.
func savedCredential(dir string) string {
	var s struct {
		Credential string `json:"credential"`
	}
	b, _ := os.ReadFile(filepath.Join(dir, "remote.json"))
	_ = json.Unmarshal(b, &s)
	return s.Credential
}

// This computer leaving forgets its credential, so turning remote access on
// again registers afresh. A relay that already refuses the credential has
// forgotten the desktop; one that fails keeps it, to try again.
func TestUnregisterForgetsTheCredential(t *testing.T) {
	status := http.StatusNoContent
	var deleted int
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "DELETE /api/v1/host" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		deleted++
		w.WriteHeader(status)
	}))
	defer relay.Close()
	for _, c := range []struct {
		status int
		kept   bool
	}{{http.StatusNoContent, false}, {http.StatusUnauthorized, false}, {http.StatusInternalServerError, true}} {
		status = c.status
		r, dir := registered(t, relay.URL)
		err := r.Unregister(context.Background())
		if (err != nil) != c.kept || (savedCredential(dir) != "") != c.kept {
			t.Errorf("relay %d: error %v, credential kept %v", c.status, err, savedCredential(dir) != "")
		}
		if !c.kept && r.Status().Enabled {
			t.Errorf("relay %d: remote access stayed on", c.status)
		}
	}
	if deleted != 3 {
		t.Errorf("the relay was asked %d times", deleted)
	}
}

// Deleting the account forgets the credential as leaving does, and so does a
// relay that has already deleted it. A subscription the relay refuses for, or
// any other failure, keeps everything to try again.
func TestDeleteAccountForgetsTheCredential(t *testing.T) {
	status := http.StatusOK
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "DELETE /api/v1/host/account" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.WriteHeader(status)
		switch status {
		case http.StatusOK:
			io.WriteString(w, `{"deleted":true,"desktops":3}`)
		case http.StatusConflict:
			io.WriteString(w, `{"error":"this account has a subscription"}`)
		}
	}))
	defer relay.Close()
	for _, c := range []struct {
		status   int
		desktops int
		err      error
		kept     bool
	}{
		{http.StatusOK, 3, nil, false},
		{http.StatusUnauthorized, 0, nil, false},
		{http.StatusConflict, 0, account.ErrSubscribed, true},
		{http.StatusInternalServerError, 0, nil, true},
	} {
		status = c.status
		r, dir := registered(t, relay.URL)
		n, err := r.DeleteAccount(context.Background())
		if n != c.desktops || (c.err != nil && !errors.Is(err, c.err)) || (err != nil) != c.kept || (savedCredential(dir) != "") != c.kept {
			t.Errorf("relay %d: %d desktops, error %v, credential kept %v", c.status, n, err, savedCredential(dir) != "")
		}
	}
}
