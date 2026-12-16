//go:build !windows && !linux

package desk

import (
	"os/exec"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// processProgram is the path of the program process pid runs, as ps names
// it: macOS gives the full path.
func processProgram(pid int) (string, error) {
	cmd := exec.Command("/bin/ps", "-o", "comm=", "-p", strconv.Itoa(pid))
	sysproc.NoWindow(cmd)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}
