package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A LaunchAgent runs the command when the user signs in, with a PATH that
// finds claude and git, and is gone once removed.
func TestALaunchAgentStartsTheCommand(t *testing.T) {
	home := t.TempDir()
	agent := LaunchAgent(home)
	if err := agent.Add(Command{Program: "/Applications/A & B/flockdeck", Args: []string{"start"}}); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "Library", "LaunchAgents", "ai.flockdeck.host.plist"); agent.Path != want {
		t.Fatalf("written to %s", agent.Path)
	}
	b, err := os.ReadFile(agent.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<key>Label</key><string>ai.flockdeck.host</string>",
		"<array><string>/Applications/A &amp; B/flockdeck</string><string>start</string></array>",
		"<key>RunAtLoad</key><true/>",
		filepath.Join(home, ".local", "bin") + ":/opt/homebrew/bin",
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the plist lacks %q:\n%s", want, b)
		}
	}
	removeAndCheck(t, agent)
}

// An XDG autostart entry runs the command with no terminal, each argument
// quoted as the desktop entry rules say, and is skipped once the program is
// gone.
func TestADesktopEntryStartsTheCommand(t *testing.T) {
	config := t.TempDir()
	entry := DesktopEntry(config)
	if err := entry.Add(Command{Program: "/opt/flock deck/flockdeck", Args: []string{"start"}}); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(config, "autostart", "flockdeck.desktop"); entry.Path != want {
		t.Fatalf("written to %s", entry.Path)
	}
	b, err := os.ReadFile(entry.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[Desktop Entry]\nType=Application\n", "\nTryExec=/opt/flock deck/flockdeck\n", "\nExec=\"/opt/flock deck/flockdeck\" start\n", "\nTerminal=false\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the entry lacks %q:\n%s", want, b)
		}
	}
	removeAndCheck(t, entry)
}

func removeAndCheck(t *testing.T, f File) {
	t.Helper()
	if has, err := f.Has(); err != nil || !has {
		t.Fatalf("Has = %v, %v after Add", has, err)
	}
	for range 2 { // removing what is gone is not an error
		if err := f.Remove(); err != nil {
			t.Fatal(err)
		}
	}
	if has, err := f.Has(); err != nil || has {
		t.Errorf("Has = %v, %v after Remove", has, err)
	}
}

func TestDesktopQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/flockdeck": "/usr/bin/flockdeck",
		"100%":               "100%%",
		"a b":                `"a b"`,
		`a"b`:                `"a\\"b"`,
		`a\b`:                `"a\\\\b"`,
		"$HOME":              `"\\$HOME"`,
		"":                   `""`,
	} {
		if got := desktopQuote(in); got != want {
			t.Errorf("desktopQuote(%q) = %s, want %s", in, got, want)
		}
	}
}
