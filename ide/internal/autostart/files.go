package autostart

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/internal/store"
)

// File is a login item kept as one file: a macOS LaunchAgent or an XDG
// autostart entry.
type File struct {
	Path   string
	render func(Command) []byte
	// off, when set, reports whether the file is there but turned off.
	off func([]byte) bool
}

// Add writes the file, replacing one there. WriteAtomic leaves a file that
// already holds the bytes alone.
func (f File) Add(c Command) error {
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	return store.WriteAtomic(f.Path, f.render(c))
}

// Remove deletes the file. One that is not there is already removed.
func (f File) Remove() error {
	if err := os.Remove(f.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Has reports whether the file is there and not turned off.
func (f File) Has() (bool, error) {
	b, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return f.off == nil || !f.off(b), nil
}

// agentLabel names the LaunchAgent, as ide/build/darwin's hand-installed one
// does, so the two never both start a host.
const agentLabel = "ai.flockdeck.host"

// LaunchAgent is the LaunchAgent in home's Library/LaunchAgents, which launchd
// starts when the user signs in.
func LaunchAgent(home string) File {
	return File{
		Path: filepath.Join(home, "Library", "LaunchAgents", agentLabel+".plist"),
		render: func(c Command) []byte {
			var b bytes.Buffer
			b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + agentLabel + `</string>
  <key>ProgramArguments</key>
  <array>`)
			for _, arg := range append([]string{c.Program}, c.Args...) {
				b.WriteString("<string>")
				_ = xml.EscapeText(&b, []byte(arg))
				b.WriteString("</string>")
			}
			b.WriteString(`</array>
  <key>EnvironmentVariables</key>
  <dict><key>PATH</key><string>`)
			// launchd does not read the shell's profile; claude and git are
			// looked for in these.
			_ = xml.EscapeText(&b, []byte(filepath.Join(home, ".local", "bin")+":/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"))
			b.WriteString(`</string></dict>
  <key>RunAtLoad</key><true/>
  <key>AbandonProcessGroup</key><true/>
</dict>
</plist>
`)
			return b.Bytes()
		},
	}
}

// DesktopEntry is the XDG autostart entry in configHome's autostart folder
// ($XDG_CONFIG_HOME, else ~/.config), which the desktop starts when the user
// signs in.
func DesktopEntry(configHome string) File {
	return File{
		Path: filepath.Join(configHome, "autostart", "flockdeck.desktop"),
		render: func(c Command) []byte {
			words := []string{desktopQuote(c.Program)}
			for _, a := range c.Args {
				words = append(words, desktopQuote(a))
			}
			// TryExec skips the entry once the program is gone, as after the
			// package is removed. It takes the path unquoted.
			return []byte("[Desktop Entry]\nType=Application\nName=Flockdeck\nComment=Start the Flockdeck host in the background\n" +
				"TryExec=" + desktopEscape(c.Program) + "\nExec=" + strings.Join(words, " ") + "\nTerminal=false\nNoDisplay=true\nX-GNOME-Autostart-enabled=true\n")
		},
		off: desktopEntryOff,
	}
}

// desktopEntryOff reports whether a desktop's startup settings turned the
// autostart entry b off, which leaves the file in place: Xfce and KDE set
// Hidden=true, GNOME sets X-GNOME-Autostart-enabled=false.
func desktopEntryOff(b []byte) bool {
	group := ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			group = line
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || group != "[Desktop Entry]" {
			continue
		}
		switch strings.TrimSpace(key) + "=" + strings.TrimSpace(value) {
		case "Hidden=true", "X-GNOME-Autostart-enabled=false":
			return true
		}
	}
	return false
}

// desktopEscape is s as a desktop entry string value: a backslash doubled,
// and a line break, which would end the value, escaped.
func desktopEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\t", `\t`, "\r", `\r`).Replace(s)
}

// desktopQuote is s as one argument of an Exec line, quoted as the Desktop
// Entry Specification says, with % doubled so it is not a field code.
func desktopQuote(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	if s != "" && !strings.ContainsAny(s, " \t\n\"'\\><~|&;$*?#()`=") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`)
	return `"` + r.Replace(s) + `"`
}
