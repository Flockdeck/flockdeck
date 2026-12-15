package proctree

import "strings"

// sameName reports whether the executable exe is the program name: on
// Windows with or without .exe, its case not counting there.
func sameName(exe, name, goos string) bool {
	if goos == "windows" {
		return strings.EqualFold(strings.TrimSuffix(strings.ToLower(exe), ".exe"), strings.ToLower(name))
	}
	return exe == name
}
