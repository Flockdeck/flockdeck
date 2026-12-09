package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/secure"
)

// legacyFixture is a state directory and a previous app's directory, both made
// in a temp dir and handed to the code, so no test reads the real config.
type legacyFixture struct {
	state, old string
	cfg        Config
	logs       *bytes.Buffer
}

func newLegacy(t *testing.T, oldFile string) legacyFixture {
	t.Helper()
	f := newFixture(t, nil)
	base := t.TempDir()
	lf := legacyFixture{state: filepath.Join(base, "flockdeck-ide"), old: filepath.Join(base, "flockdeck"), logs: &bytes.Buffer{}}
	if err := os.MkdirAll(lf.state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(lf.old, 0o700); err != nil {
		t.Fatal(err)
	}
	if oldFile != "" {
		oldFile = strings.ReplaceAll(oldFile, "RELAY", f.relay.srv.URL)
		if err := os.WriteFile(filepath.Join(lf.old, remoteFile), []byte(oldFile), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lf.cfg = f.cfg
	lf.cfg.StateDir, lf.cfg.LegacyDir = lf.state, lf.old
	lf.cfg.RelayURL, lf.cfg.Credential = "", ""
	lf.cfg.Log = log.New(lf.logs, "", 0)
	return lf
}

func (lf legacyFixture) saved(t *testing.T) (settings, bool) {
	t.Helper()
	var s settings
	b, err := os.ReadFile(filepath.Join(lf.state, remoteFile))
	if os.IsNotExist(err) {
		return s, false
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s, true
}

func TestImportKeepsTheOldAccount(t *testing.T) {
	for _, c := range []struct {
		name, file string
		enabled    bool
	}{
		{"enabled is absent, so on", `{"relay":"RELAY","hostId":"h","accountId":"a","token":"` + credential + `"}`, true},
		{"enabled", `{"relay":"RELAY","token":"` + credential + `","enabled":true}`, true},
		{"switched off", `{"relay":"RELAY","token":"` + credential + `","enabled":false}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			lf := newLegacy(t, c.file)
			before, _ := os.ReadFile(filepath.Join(lf.old, remoteFile))
			r := NewRemote(lf.cfg, "build-01")
			t.Cleanup(r.Close)
			set, ok := lf.saved(t)
			if !ok || set.Credential != credential || set.Enabled != c.enabled || !set.Imported || set.Relay == "" {
				t.Fatalf("saved %+v %v", set, ok)
			}
			if _, err := secure.LoadHostIdentity(lf.state); err != nil {
				t.Fatal("no host identity was made:", err)
			}
			if st := r.Status(); st.Enabled != c.enabled || !st.Imported {
				t.Fatalf("status %+v", st)
			}
			after, _ := os.ReadFile(filepath.Join(lf.old, remoteFile))
			if !bytes.Equal(before, after) {
				t.Fatal("the old file was changed")
			}
			if strings.Contains(lf.logs.String(), credential) {
				t.Fatal("the token was logged:", lf.logs.String())
			}
		})
	}
}

// The credential is sent as the previous app sent it: Authorization: Bearer
// and the token as it was written. The relay's IDE channel reads it with the
// same hostByBearer as the older channel, so a relay that takes the token for
// one takes it for the other. The test relay accepts only that header.
func TestImportedCredentialDialsAsTheOldAppDid(t *testing.T) {
	lf := newLegacy(t, `{"relay":"RELAY","token":"`+credential+`"}`)
	r := NewRemote(lf.cfg, "build-01")
	t.Cleanup(r.Close)
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "connected with the imported token", func() bool { return r.Status().Connected })
	if strings.Contains(lf.logs.String(), credential) {
		t.Fatal("the token was logged:", lf.logs.String())
	}
}

func TestImportMapsTheOldDefaultRelayOnly(t *testing.T) {
	for in, want := range map[string]string{
		"https://relay.flockdeck.ai":   DefaultRelay,
		"https://relay.flockdeck.ai/":  DefaultRelay,
		"":                             DefaultRelay,
		"https://relay.example.com":    "https://relay.example.com",
		"https://remote.flockdeck.ai/": "https://remote.flockdeck.ai",
		"https://remote.other.example": "https://remote.other.example",
	} {
		lf := newLegacy(t, "")
		file := `{"relay":"` + in + `","token":"` + credential + `"}`
		if err := os.WriteFile(filepath.Join(lf.old, remoteFile), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		NewRemote(lf.cfg, "build-01")
		if set, ok := lf.saved(t); !ok || set.Relay != want {
			t.Errorf("relay %q became %q, want %q", in, set.Relay, want)
		}
	}
}

func TestImportSkipsWhatIsNotUsable(t *testing.T) {
	for name, file := range map[string]string{
		"no file":       "",
		"empty":         " ",
		"corrupt":       `{"relay": "https://x.example", "token": `,
		"not an object": `["token"]`,
		"no token":      `{"relay":"RELAY","hostId":"h","enabled":true}`,
		"blank token":   `{"relay":"RELAY","token":"  "}`,
		"a bad relay":   `{"relay":"ftp://x.example/path","token":"` + credential + `"}`,
		"a relay path":  `{"relay":"https://x.example/a/b","token":"` + credential + `"}`,
		"plain http":    `{"relay":"http://relay.example.com","token":"` + credential + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			lf := newLegacy(t, file)
			before, _ := os.ReadFile(filepath.Join(lf.old, remoteFile))
			r := NewRemote(lf.cfg, "build-01")
			if _, ok := lf.saved(t); ok {
				t.Fatal("something was saved")
			}
			// Only a token that could not be kept is something to show.
			unusable := name == "a bad relay" || name == "a relay path" || name == "plain http"
			if st := r.Status(); st.Enabled || st.Imported || (st.Error != "") != unusable {
				t.Fatalf("status %+v", st)
			}
			if _, err := secure.LoadHostIdentity(lf.state); err == nil {
				t.Fatal("a host identity was made for nothing")
			}
			if after, _ := os.ReadFile(filepath.Join(lf.old, remoteFile)); !bytes.Equal(before, after) {
				t.Fatal("the old file was changed")
			}
		})
	}
}

func TestImportNeverReplacesTheIDEsOwnFile(t *testing.T) {
	lf := newLegacy(t, `{"relay":"RELAY","token":"`+credential+`"}`)
	own := `{"enabled":false,"relay":"https://mine.example","credential":"own-token"}`
	if err := os.WriteFile(filepath.Join(lf.state, remoteFile), []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRemote(lf.cfg, "build-01")
	set, _ := lf.saved(t)
	if set.Credential != "own-token" || set.Imported || r.Status().Imported {
		t.Fatalf("%+v", set)
	}
	if got, _ := os.ReadFile(filepath.Join(lf.state, remoteFile)); string(got) != own {
		t.Fatal("the IDE's file was rewritten:", string(got))
	}
}

func TestImportHappensOnce(t *testing.T) {
	lf := newLegacy(t, `{"relay":"RELAY","token":"`+credential+`"}`)
	r := NewRemote(lf.cfg, "build-01")
	if err := r.Disable(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The old account changes, and the IDE's own file wins from now on.
	if err := os.WriteFile(filepath.Join(lf.old, remoteFile), []byte(`{"relay":"RELAY","token":"another"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r = NewRemote(lf.cfg, "build-01")
	if set, _ := lf.saved(t); set.Credential != credential || set.Enabled {
		t.Fatalf("%+v", set)
	}
	_ = r
}

func TestNoLegacyDirMeansNoImport(t *testing.T) {
	lf := newLegacy(t, `{"relay":"RELAY","token":"`+credential+`"}`)
	lf.cfg.LegacyDir = ""
	NewRemote(lf.cfg, "build-01")
	if _, ok := lf.saved(t); ok {
		t.Fatal("imported with no directory to read")
	}
}

// breakIdentity leaves host keys that cannot be loaded, so the import fails.
func breakIdentity(t *testing.T, stateDir string) {
	t.Helper()
	dir := filepath.Join(stateDir, "identity")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mldsa.seed"), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAFailedImportIsLoggedAndShown(t *testing.T) {
	lf := newLegacy(t, `{"relay":"RELAY","token":"`+credential+`"}`)
	breakIdentity(t, lf.state)
	r := NewRemote(lf.cfg, "build-01")
	t.Cleanup(r.Close)
	st := r.Status()
	if !strings.Contains(st.Error, "previous version") || strings.Contains(st.Error, credential) {
		t.Fatalf("status %+v", st)
	}
	if !strings.Contains(lf.logs.String(), "previous version") || strings.Contains(lf.logs.String(), credential) {
		t.Fatal("log:", lf.logs.String())
	}

	// Neither switch may write a settings file that would end the retries or
	// register a second account in place of the old one.
	if err := r.Disable(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Enable(context.Background(), EnableOptions{}); err == nil || !strings.Contains(err.Error(), "previous version") {
		t.Fatal("enable:", err)
	}
	if _, ok := lf.saved(t); ok {
		t.Fatal("a settings file was written")
	}

	// Once the cause is gone, turning it on carries the account over.
	if err := os.RemoveAll(filepath.Join(lf.state, "identity")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Enable(context.Background(), EnableOptions{}); err != nil {
		t.Fatal(err)
	}
	set, ok := lf.saved(t)
	if !ok || set.Credential != credential || !set.Imported || !set.Enabled {
		t.Fatalf("saved %+v %v", set, ok)
	}
	if st := r.Status(); strings.Contains(st.Error, "previous version") {
		t.Fatalf("status %+v", st)
	}
}
