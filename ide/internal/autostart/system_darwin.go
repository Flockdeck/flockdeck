package autostart

import "os"

// System is where this computer keeps what starts at sign-in: a LaunchAgent
// in the user's home.
func System() (LoginItems, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return LaunchAgent(home), nil
}
