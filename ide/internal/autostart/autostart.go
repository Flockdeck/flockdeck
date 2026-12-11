// Package autostart starts the host in the background when the user signs in
// to the computer. It is on by default: the first host to start adds itself to
// what the system starts at sign-in, once, and from then on only the user's
// choice changes that.
package autostart

import (
	"fmt"
	"path/filepath"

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
// entry elsewhere. Each holds at most one entry for Flockdeck.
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

// FirstStart applies the default, on, when the setting has never been chosen.
func (a *Autostart) FirstStart() error {
	chosen, err := a.choices.Chosen()
	if err != nil || chosen {
		return err
	}
	return a.Set(true)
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
