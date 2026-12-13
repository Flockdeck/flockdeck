//go:build !windows

package main

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// alive reports whether the process pid is running. A zombie is not: it has
// ended, and only waits for its parent to notice. ps tells the two apart on
// Linux and macOS alike.
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return syscall.Kill(pid, 0) == nil
	}
	return !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

// freeze stops the process pid, as a computer going to sleep does, or with
// stop false starts it again.
func freeze(pid int, stop bool) error {
	if stop {
		return syscall.Kill(pid, syscall.SIGSTOP)
	}
	return syscall.Kill(pid, syscall.SIGCONT)
}
