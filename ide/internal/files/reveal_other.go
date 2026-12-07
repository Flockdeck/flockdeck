//go:build !windows && !darwin

package files

import (
	"os/exec"
	"path/filepath"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

func revealCommand(path string, dir bool) *exec.Cmd {
	if !dir {
		path = filepath.Dir(path)
	}
	cmd := exec.Command("xdg-open", path)
	sysproc.NoWindow(cmd)
	return cmd
}
