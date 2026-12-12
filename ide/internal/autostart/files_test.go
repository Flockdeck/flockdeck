package autostart

import (
	"bytes"
	"errors"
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

// A LaunchAgent the user installed by hand under Flockdeck's name, such as
// ide/build/darwin's, starts the host itself. Flockdeck leaves it as it is,
// reads the setting as on, and says how to turn it off. One Flockdeck wrote is
// still rewritten for a program that moved.
func TestALaunchAgentTheUserInstalledIsLeftAlone(t *testing.T) {
	agent := LaunchAgent(t.TempDir())
	if err := agent.Add(Command{Program: "/Users/zoë/Downloads/A & B/flockdeck", Args: []string{"start"}}); err != nil {
		t.Fatal(err)
	}
	moved := Command{Program: "/Applications/Flockdeck.app/Contents/MacOS/flockdeck-app", Args: []string{"--background"}}
	if err := agent.Add(moved); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(agent.Path); err != nil || !strings.Contains(string(b), "flockdeck-app</string>") {
		t.Fatalf("Flockdeck's own agent was not rewritten for the moved program: %v\n%s", err, b)
	}

	hand, err := os.ReadFile(filepath.Join("..", "..", "build", "darwin", "ai.flockdeck.host.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agent.Path, hand, 0o600); err != nil {
		t.Fatal(err)
	}
	a := New(agent, InStateDir(t.TempDir()), moved)
	if err := a.Started(); err != nil {
		t.Fatal(err)
	}
	if err := a.Set(true); err != nil {
		t.Fatal(err)
	}
	if !on(t, a) {
		t.Error("the hand-installed agent starts the host, but the setting reads as off")
	}
	if err := a.Set(false); !errors.Is(err, ErrAgentStarts) {
		t.Errorf("turning it off = %v", err)
	}
	if b, err := os.ReadFile(agent.Path); err != nil || !bytes.Equal(b, hand) {
		t.Errorf("the hand-installed agent was changed: %v\n%s", err, b)
	}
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

// An entry the desktop's own startup settings turned off reads as off: Xfce
// and KDE set Hidden, GNOME sets X-GNOME-Autostart-enabled, and the desktop
// then starts nothing.
func TestADesktopEntryTurnedOffByTheDesktopReadsAsOff(t *testing.T) {
	for line, has := range map[string]bool{
		"Hidden=true":                     false,
		"Hidden = true":                   false,
		"X-GNOME-Autostart-enabled=false": false,
		"Hidden=false":                    true,
		"X-GNOME-Autostart-enabled=true":  true,
	} {
		entry := DesktopEntry(t.TempDir())
		if err := entry.Add(Command{Program: "/usr/bin/flockdeck", Args: []string{"start"}}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(entry.Path)
		if err != nil {
			t.Fatal(err)
		}
		b = []byte(strings.Replace(string(b), "X-GNOME-Autostart-enabled=true\n", "", 1) + line + "\n")
		if err := os.WriteFile(entry.Path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := entry.Has(); err != nil || got != has {
			t.Errorf("with %s, Has = %v, %v", line, got, err)
		}
	}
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
