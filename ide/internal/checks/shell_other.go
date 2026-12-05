//go:build !windows

package checks

import (
	"os/exec"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

func shell(command string) *exec.Cmd {
	cmd := exec.Command("/bin/sh", "-c", command)
	sysproc.NoWindow(cmd)
	return cmd
}
