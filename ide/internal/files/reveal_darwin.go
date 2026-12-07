package files

import (
	"os/exec"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

func revealCommand(path string, _ bool) *exec.Cmd {
	cmd := exec.Command("/usr/bin/open", "-R", path)
	sysproc.NoWindow(cmd)
	return cmd
}
