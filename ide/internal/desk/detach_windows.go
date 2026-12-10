package desk

import (
	"errors"
	"os/exec"
	"syscall"
)

const (
	createNoWindow         = 0x08000000
	createBreakawayFromJob = 0x01000000
)

// Detach makes cmd outlive this process, with no console window. It also
// leaves any job object this process is in: started from a terminal in the
// IDE, the window and the host would otherwise be in that terminal's job, and
// end with it, or with a host that crashed.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP | createBreakawayFromJob}
}

// stayInJob takes the breakaway out of cmd, for a parent whose job does not
// allow it. It reports whether there was one.
func stayInJob(cmd *exec.Cmd) bool {
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&createBreakawayFromJob == 0 {
		return false
	}
	cmd.SysProcAttr.CreationFlags &^= createBreakawayFromJob
	return true
}

// breakawayRefused is the error of a start that asked to leave a job that
// does not let it.
func breakawayRefused(err error) bool { return errors.Is(err, syscall.ERROR_ACCESS_DENIED) }
