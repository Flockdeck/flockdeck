package files

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

func revealCommand(path string, _ bool) *exec.Cmd {
	cmd := exec.Command(filepath.Join(windowsDir(), "explorer.exe"))
	// Explorer reads its own command line: the quotes go round the path only.
	// A Windows name cannot hold a quote.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	// internal/sysproc's guard requires this on every command.
	sysproc.NoWindow(cmd)
	return cmd
}

// By full path, so that a project cannot put its own explorer in the way.
func windowsDir() string {
	if d := os.Getenv("SystemRoot"); d != "" {
		return d
	}
	return `C:\Windows`
}
