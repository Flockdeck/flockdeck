package desk

import (
	"os/exec"
	"syscall"
)

// Detach makes cmd outlive this process, with no console window.
func Detach(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP}
}
