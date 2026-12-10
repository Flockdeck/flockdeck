//go:build !windows

package desk

import (
	"os/exec"
	"syscall"
)

// Detach makes cmd outlive this process.
func Detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func stayInJob(*exec.Cmd) bool { return false }

func breakawayRefused(error) bool { return false }
