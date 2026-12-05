package checks

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// shell runs one command line as cmd would read it. The line is passed as it
// is: Go's quoting of an argument is not cmd's.
func shell(command string) *exec.Cmd {
	cmd := exec.Command("cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + command + `"`}
	// cmd would otherwise run a go.bat or npm.cmd lying in the checkout.
	cmd.Env = append(os.Environ(), "NoDefaultCurrentDirectoryInExePath=1")
	sysproc.NoWindow(cmd)
	return cmd
}
