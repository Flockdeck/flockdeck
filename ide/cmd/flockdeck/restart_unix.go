//go:build !windows

package main

import (
	"io"
	"os"
	"syscall"
)

// startAgain replaces this process with the program as it now is on disk. The
// process id stays, so systemd and launchd see no restart.
func startAgain(exe string, args []string, _, _ io.Writer) error {
	return syscall.Exec(exe, append([]string{exe}, args...), os.Environ())
}
