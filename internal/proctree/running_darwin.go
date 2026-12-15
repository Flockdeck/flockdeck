package proctree

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Running reports whether a process of the program name runs, and whether
// that could be told at all, from one run of ps.
func Running(name string) (running, known bool) {
	cmd := exec.Command("/bin/ps", "-A", "-o", "comm=")
	sysproc.NoWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false, false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if sameName(filepath.Base(strings.TrimSpace(line)), name, "darwin") {
			return true, true
		}
	}
	return false, true
}
