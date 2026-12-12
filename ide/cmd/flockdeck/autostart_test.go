package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/autostart"
)

// flockdeck autostart turns starting at sign-in on and off, and says which.
func TestAutostartCommand(t *testing.T) {
	freshState(t)
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(config, "autostart", "flockdeck.desktop")
	for _, step := range []struct {
		arg, said string
		there     bool
	}{
		{"status", "Flockdeck does not start when you sign in.\n", false},
		{"on", "Flockdeck starts in the background when you sign in.\n", true},
		{"status", "Flockdeck starts in the background when you sign in.\n", true},
		{"off", "Flockdeck does not start when you sign in.\n", false},
	} {
		var out, errOut bytes.Buffer
		if code := autostartCommand([]string{step.arg}, &out, &errOut); code != 0 || out.String() != step.said {
			t.Fatalf("autostart %s: %d, %q, %q", step.arg, code, out.String(), errOut.String())
		}
		if _, err := os.Stat(entry); (err == nil) != step.there {
			t.Fatalf("after autostart %s the entry is there: %v", step.arg, err == nil)
		}
	}
	for _, args := range [][]string{nil, {"maybe"}, {"on", "off"}} {
		if code := autostartCommand(args, &bytes.Buffer{}, &bytes.Buffer{}); code != 2 {
			t.Errorf("autostart %q: %d", args, code)
		}
	}
}

// A program go test or go run built is not added to what starts at sign-in
// by its first start.
func TestABuiltProgramIsNotAddedAtItsFirstStart(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !built(self) {
		t.Errorf("%s is taken for an installed program", self)
	}
	if built(filepath.Join(filepath.Dir(filepath.Clean(os.TempDir())), "Programs", "Flockdeck", "flockdeck.exe")) {
		t.Error("an installed program is taken for a built one")
	}
}

// Sign-in starts the desktop app in the background where it is installed,
// on every system, so its tray shows; with the host alone, as from the CLI
// install, the host starts by itself.
func TestSignInStartsTheAppWhereItIsInstalled(t *testing.T) {
	self := "/opt/flockdeck/flockdeck"
	app := "/opt/flockdeck/flockdeck-app"
	withApp := backgroundStart(self, func(string) (string, bool) { return app, true })
	if withApp.Program != app || !slices.Equal(withApp.Args, []string{"--background"}) {
		t.Errorf("with the app: %+v", withApp)
	}
	hostOnly := backgroundStart(self, func(string) (string, bool) { return "", false })
	if hostOnly.Program != self || !slices.Equal(hostOnly.Args, []string{"start"}) {
		t.Errorf("with the host alone: %+v", hostOnly)
	}
	// The XDG entry and the LaunchAgent run it as given.
	entry := autostart.DesktopEntry(t.TempDir())
	if err := entry.Add(withApp); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(entry.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "Exec="+app+" --background\n") {
		t.Errorf("the entry runs:\n%s", b)
	}
}

// Sign-in runs only a desktop app from where Flockdeck installs it: beside
// the host, in the bundle a linked host is in, or the system's own install
// place. A flockdeck-app found on PATH, which could be a folder in someone's
// repository, is never registered to run at every sign-in.
func TestSignInNeverTakesTheAppFromPath(t *testing.T) {
	onPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(onPath, appName()), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", onPath)
	self := filepath.Join(t.TempDir(), "flockdeck")
	if app, ok := signInApp(self); ok {
		t.Fatalf("sign-in would run %s, from PATH", app)
	}
	standard := standardApps()
	if len(standard) == 0 {
		t.Fatal("no standard install place on this system")
	}
	if err := os.MkdirAll(filepath.Dir(standard[0]), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(standard[0], []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The test home is the whole run's: the next test must not find it.
	t.Cleanup(func() { os.Remove(standard[0]) })
	if app, ok := signInApp(self); !ok || app != standard[0] {
		t.Fatalf("signInApp() = %q, %v; want the installed %s", app, ok, standard[0])
	}
}

// A developer's own build, not stamped with a release, is not added at its
// first start wherever it is: it would use up the one first start, so the
// release installed later never starts at sign-in, and the entry would point
// at a checkout.
func TestADevelopersBuildIsNotAddedAtItsFirstStart(t *testing.T) {
	installed := filepath.Join(filepath.Dir(filepath.Clean(os.TempDir())), "Programs", "Flockdeck", "flockdeck.exe")
	for version, adds := range map[string]bool{
		"v1.0.12":                  true,
		"v1.1.0-rc.1":              true,
		"dev":                      false,
		"v1.0.12-3-g720b6cc":       false,
		"v1.0.12-3-g720b6cc-dirty": false,
		"720b6cc":                  false,
	} {
		if got := addsItself(installed, version); got != adds {
			t.Errorf("a build stamped %q is added at its first start: %v", version, got)
		}
	}
}
