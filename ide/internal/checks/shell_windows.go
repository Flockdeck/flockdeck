package checks

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// shell runs one command line as cmd would read it. The line is passed as it
// is: Go's quoting of an argument is not cmd's.
func shell(command string) *exec.Cmd {
	// The system's own cmd.exe, as terminals use, not the first one on PATH.
	cmd := exec.Command(filepath.Join(sysproc.SystemRoot(), "System32", "cmd.exe"))
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + command + `"`}
	// cmd would otherwise run a go.bat or npm.cmd lying in the checkout.
	cmd.Env = append(os.Environ(), sysproc.NoCwdSearch)
	sysproc.NoWindow(cmd)
	return cmd
}
