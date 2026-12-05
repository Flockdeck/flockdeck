//go:build !windows && !darwin

package files

import (
	"os/exec"
	"path/filepath"
)

func revealCommand(path string, dir bool) *exec.Cmd {
	if !dir {
		path = filepath.Dir(path)
	}
	return exec.Command("xdg-open", path)
}
