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
