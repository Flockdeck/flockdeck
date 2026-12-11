//go:build !windows && !darwin

package autostart

import "os"

// System is where this computer keeps what starts at sign-in: an XDG
// autostart entry in the user's config folder.
func System() (LoginItems, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return DesktopEntry(dir), nil
}
