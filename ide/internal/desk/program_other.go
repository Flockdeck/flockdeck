//go:build !windows && !linux

package desk

import (
	"os/exec"
	"strconv"
	"strings"
)

// processProgram is the path of the program process pid runs, as ps names
// it: macOS gives the full path.
func processProgram(pid int) (string, error) {
	out, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
	return strings.TrimSpace(string(out)), err
}
