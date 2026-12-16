// Package autostart starts the host in the background when the user signs in
// to the computer. It is on by default: the first host to start adds itself to
// what the system starts at sign-in, once, and from then on only the user's
// choice changes that.
package autostart

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/statefile"
)

// Command starts the host in the background, with no window. Args are plain
// words, with no spaces or quotes.
type Command struct {
	Program string
	Args    []string
}

// LoginItems is where the system keeps the programs it starts when the user
// signs in: the Run key on Windows, a LaunchAgent on macOS, an XDG autostart
// entry elsewhere. Each holds at most one entry for Flockdeck. Add writes
// nothing when the entry already starts the command.
type LoginItems interface {
	Add(Command) error
	Remove() error
	Has() (bool, error)
}

// Choices remembers that the setting has been chosen, by the user or by the
// first start, so that the default is applied once.
type Choices interface {
	Chosen() (bool, error)
	Choose() error
}

// Autostart turns starting at sign-in on and off.
type Autostart struct {
	items   LoginItems
	choices Choices
	cmd     Command
}

// New returns the setting kept in items, which starts cmd.
func New(items LoginItems, choices Choices, cmd Command) *Autostart {
	return &Autostart{items: items, choices: choices, cmd: cmd}
}

// On reports whether the host starts at sign-in.
func (a *Autostart) On() (bool, error) {
	on, err := a.items.Has()
	if err != nil {
		return false, fmt.Errorf("reading what starts at sign-in: %w", err)
	}
	return on, nil
}

// Set adds the host to what starts at sign-in, or takes it off.
func (a *Autostart) Set(on bool) error {
	if on {
		if err := a.items.Add(a.cmd); err != nil {
			return fmt.Errorf("adding Flockdeck to what starts at sign-in: %w", err)
		}
	} else if err := a.items.Remove(); err != nil {
		return fmt.Errorf("removing Flockdeck from what starts at sign-in: %w", err)
	}
	return a.choices.Choose()
}

// Started applies the default, on, when the setting has never been chosen.
// After that, while it is on, it points the entry at this program, which may
// have moved since the entry was written: a copy run from Downloads and then
// put in place, or one the window was installed beside since. A program run
// from the temporary folder, a build being tried say, does neither: it would
// take sign-in from the installed one, and be cleaned away.
func (a *Autostart) Started() error {
	if inTemp(a.cmd.Program) {
		return nil
	}
	chosen, err := a.choices.Chosen()
	if err != nil {
		return err
	}
	if !chosen {
		return a.Set(true)
	}
	on, err := a.On()
	if err != nil || !on {
		return err
	}
	if err := a.items.Add(a.cmd); err != nil {
		return fmt.Errorf("pointing what starts at sign-in at this program: %w", err)
	}
	return nil
}

// ChoiceFile keeps the choice in autostart.json in the state directory.
type ChoiceFile struct{ Path string }

// InStateDir is the choice file of the state directory dir.
func InStateDir(dir string) ChoiceFile {
	return ChoiceFile{Path: filepath.Join(dir, "autostart.json")}
}

type choice struct {
	Chosen bool `json:"chosen"`
}

// Chosen reports whether the setting was ever chosen.
func (f ChoiceFile) Chosen() (bool, error) {
	var c choice
	_, err := statefile.Load(f.Path, &c)
	return c.Chosen, err
}

// Choose records that the setting was chosen.
func (f ChoiceFile) Choose() error { return statefile.Save(f.Path, choice{Chosen: true}) }

// inTemp reports whether program is in the system's temporary folder.
func inTemp(program string) bool {
	temp, at := resolved(os.TempDir()), resolved(program)
	if runtime.GOOS == "windows" {
		temp, at = strings.ToLower(temp), strings.ToLower(at)
	}
	rel, err := filepath.Rel(temp, at)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolved is path with its links followed as far as it exists, so that
// macOS's /var and /private/var are one folder.
func resolved(path string) string {
	path = filepath.Clean(path)
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	if r, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(r, filepath.Base(path))
	}
	return path
}
