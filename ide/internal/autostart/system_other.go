//go:build !windows && !darwin

package autostart

import "os"

// System is where this computer keeps what starts at sign-in: the systemd
// user unit when it is enabled, else an XDG autostart entry in the user's
// config folder.
func System() (LoginItems, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return Linux(dir), nil
}
