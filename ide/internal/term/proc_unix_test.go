//go:build !windows

package term

import "syscall"

// The child ignores the hangup, so only the kill ends it.
func childArgv() []string {
	return []string{"/bin/sh", "-c", `(trap '' HUP; exec sleep 30) & echo "CHILD=$!="; wait`}
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }
