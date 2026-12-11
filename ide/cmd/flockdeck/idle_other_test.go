//go:build !windows

package main

import (
	"syscall"
	"time"
)

// hostCPU is the CPU time this process has used.
func hostCPU() time.Duration {
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) != nil {
		return 0
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}
