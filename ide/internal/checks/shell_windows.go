package checks

import (
	"os/exec"
	"syscall"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// shell runs one command line as cmd would read it. The line is passed as it
// is: Go's quoting of an argument is not cmd's.
func shell(command string) *exec.Cmd {
	cmd := exec.Command("cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + command + `"`}
	sysproc.NoWindow(cmd)
	return cmd
}
