//go:build !windows

package main

import "syscall"

// alive reports whether the process pid is running.
func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// freeze stops the process pid, as a computer going to sleep does, or with
// stop false starts it again.
func freeze(pid int, stop bool) error {
	if stop {
		return syscall.Kill(pid, syscall.SIGSTOP)
	}
	return syscall.Kill(pid, syscall.SIGCONT)
}
