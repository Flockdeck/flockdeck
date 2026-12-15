package proctree

import (
	"os"
	"path/filepath"
	"strings"
)

// Running reports whether a process of the program name runs, and whether
// that could be told at all. /proc/<pid>/comm holds the first 15 bytes of
// the name.
func Running(name string) (running, known bool) {
	comms, err := filepath.Glob("/proc/[0-9]*/comm")
	if err != nil || len(comms) == 0 {
		return false, false
	}
	for _, c := range comms {
		b, err := os.ReadFile(c)
		if err == nil && sameName(strings.TrimSpace(string(b)), name, "linux") {
			return true, true
		}
	}
	return false, true
}
