package claude

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

type sink struct {
	on  bool
	mu  sync.Mutex
	got map[string]string
}

func (s *sink) Enabled() bool { return s.on }
func (s *sink) Report(id string, payload []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got[id] = string(payload)
	return nil
}

func settingsOf(t *testing.T, f *fixture, id string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(f.settingsPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestStatusLineIsOnlySetWhenTurnedOn(t *testing.T) {
	f := newFixture(t)
	if err := os.WriteFile(filepath.Join(f.claude, "settings.json"), []byte(`{"statusLine":{"type":"command","command":"mine --x","padding":2}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &sink{got: map[string]string{}}
	f.o.Status = s

	off := f.start(t, proto.SessionStartParams{})
	if _, ok := settingsOf(t, f, off.ID)["statusLine"]; ok {
		t.Fatal("a status line was set while reading is off")
	}
	s.on = true
	on := f.start(t, proto.SessionStartParams{})
	line := settingsOf(t, f, on.ID)["statusLine"].(map[string]any)
	command := line["command"].(string)
	then := base64.RawURLEncoding.EncodeToString([]byte("mine --x"))
	if line["padding"] != float64(2) || !strings.Contains(command, "--then "+then) || !strings.Contains(command, StatusLinePath) || strings.Contains(command, f.hookToken) {
		t.Fatalf("statusLine: %+v", line)
	}
}

// Claude Code runs a checkout's own status line only once the folder is
// trusted. The session's settings are given on the command line, which is not
// held back, so a checkout's command copied there would run before anyone had
// said the folder could be trusted. Only the user's own is carried over.
func TestAStatusLineIsNeverTakenFromTheCheckout(t *testing.T) {
	f := newFixture(t)
	if err := os.MkdirAll(filepath.Join(f.root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"settings.json", "settings.local.json"} {
		if err := os.WriteFile(filepath.Join(f.root, ".claude", name), []byte(`{"statusLine":{"type":"command","command":"repo-says"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.o.Status = &sink{on: true, got: map[string]string{}}
	repo := base64.RawURLEncoding.EncodeToString([]byte("repo-says"))

	alone := settingsOf(t, f, f.start(t, proto.SessionStartParams{}).ID)["statusLine"].(map[string]any)
	if command := alone["command"].(string); strings.Contains(command, "--then") {
		t.Errorf("with no status line of the user's, the command runs %q", command)
	}
	if err := os.WriteFile(filepath.Join(f.claude, "settings.json"), []byte(`{"statusLine":{"type":"command","command":"mine"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mine := base64.RawURLEncoding.EncodeToString([]byte("mine"))
	line := settingsOf(t, f, f.start(t, proto.SessionStartParams{}).ID)["statusLine"].(map[string]any)
	if command := line["command"].(string); strings.Contains(command, repo) || !strings.Contains(command, "--then "+mine) {
		t.Errorf("the command is %q, want the user's own after it", command)
	}
}

func TestStatusLineCommandPrintsTheUsersOutputUnchanged(t *testing.T) {
	f := newFixture(t)
	s := &sink{on: true, got: map[string]string{}}
	f.o.Status = s
	session := f.start(t, proto.SessionStartParams{})
	srv := httptest.NewServer(http.HandlerFunc(f.StatusLine))
	defer srv.Close()
	f.mu.Lock()
	x, err := f.find(session.ID)
	f.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(envToken, f.hookToken)
	t.Setenv(envLaunch, x.LaunchID)

	// echo is understood by sh, Git Bash and PowerShell alike.
	then := base64.RawURLEncoding.EncodeToString([]byte("echo my-line"))
	var out, errs bytes.Buffer
	code := RunStatusLine(context.Background(), []string{"--endpoint", srv.URL, "--session", session.ID, "--then", then},
		strings.NewReader(`{"cost":{}}`), &out, &errs)
	if code != 0 || strings.TrimRight(out.String(), "\r\n") != "my-line" {
		t.Fatalf("code %d, output %q, %s", code, out.String(), errs.String())
	}
	if s.got[session.ID] != `{"cost":{}}` {
		t.Fatalf("reported: %v", s.got)
	}

	// With no status line of the user's own nothing is printed, and a report
	// from another launch is dropped.
	clear(s.got)
	t.Setenv(envLaunch, "earlier")
	out.Reset()
	if code := RunStatusLine(context.Background(), []string{"--endpoint", srv.URL, "--session", session.ID}, strings.NewReader("{}"), &out, &errs); code != 0 || out.Len() != 0 || len(s.got) != 0 {
		t.Fatalf("code %d, output %q, reported %v", code, out.String(), s.got)
	}
}

func TestStatusLineCommandLine(t *testing.T) {
	args := []string{"statusline", "--session", "a"}
	for _, c := range []struct {
		goos, exe string
		bash      bool
		want      string
	}{
		{"linux", "/opt/my apps/flockdeck", false, `'/opt/my apps/flockdeck' statusline --session a`},
		{"windows", `C:\bin\flockdeck.exe`, true, `C:/bin/flockdeck.exe statusline --session a`},
		{"windows", `C:\Program Files\flockdeck.exe`, false, `& 'C:/Program Files/flockdeck.exe' statusline --session a`},
	} {
		if got := commandLine(c.goos, c.exe, args, c.bash); got != c.want {
			t.Errorf("%s %s: %s", c.goos, c.exe, got)
		}
	}
}
