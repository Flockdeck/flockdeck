package files

import (
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

func revealCommand(path string, _ bool) *exec.Cmd {
	cmd := exec.Command(filepath.Join(sysproc.SystemRoot(), "explorer.exe"))
	// Explorer reads its own command line: the quotes go round the path only.
	// A Windows name cannot hold a quote.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	// internal/sysproc's guard requires this on every command.
	sysproc.NoWindow(cmd)
	return cmd
}
