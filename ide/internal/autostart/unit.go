package autostart

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// unitName is the systemd user unit ide/build/linux installs.
const unitName = "flockdeck.service"

// ErrUnitStarts is the answer to turning starting at sign-in off while the
// systemd user unit, which only systemctl turns off, starts the host.
var ErrUnitStarts = errors.New("Flockdeck's systemd user unit starts it at sign-in; turn that off with: systemctl --user disable flockdeck")

// UnlessUnit keeps the host's sign-in start in Entry, an XDG autostart entry,
// unless the systemd user unit is enabled, which then starts the host alone:
// the two at once would race to start it at every sign-in.
type UnlessUnit struct {
	Entry LoginItems
	// Wants are the folders systemctl enable links the unit into, for this
	// user and for every user.
	Wants []string
}

// Linux is the sign-in start of a user whose config folder is configHome
// ($XDG_CONFIG_HOME, else ~/.config).
func Linux(configHome string) UnlessUnit {
	return UnlessUnit{
		Entry: DesktopEntry(configHome),
		Wants: []string{
			filepath.Join(configHome, "systemd", "user", "default.target.wants"),
			"/etc/systemd/user/default.target.wants",
		},
	}
}

// enabled reports whether the unit is enabled for this user.
func (u UnlessUnit) enabled() (bool, error) {
	for _, dir := range u.Wants {
		_, err := os.Lstat(filepath.Join(dir, unitName))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

// Add writes the entry, or with the unit enabled removes any entry, so that
// only the unit starts the host.
func (u UnlessUnit) Add(c Command) error {
	unit, err := u.enabled()
	if err != nil {
		return err
	}
	if unit {
		return u.Entry.Remove()
	}
	return u.Entry.Add(c)
}

// Remove deletes the entry. With the unit enabled the host still starts at
// sign-in, so that is an error which says how to turn the unit off.
func (u UnlessUnit) Remove() error {
	if err := u.Entry.Remove(); err != nil {
		return err
	}
	unit, err := u.enabled()
	if err != nil {
		return err
	}
	if unit {
		return ErrUnitStarts
	}
	return nil
}

// Has reports whether the entry or the unit starts the host.
func (u UnlessUnit) Has() (bool, error) {
	unit, err := u.enabled()
	if err != nil || unit {
		return unit, err
	}
	return u.Entry.Has()
}
