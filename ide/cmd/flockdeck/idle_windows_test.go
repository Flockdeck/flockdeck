package main

import (
	"syscall"
	"time"
)

// hostCPU is the CPU time this process has used.
func hostCPU() time.Duration {
	var c, e, k, u syscall.Filetime
	if syscall.GetProcessTimes(syscall.Handle(^uintptr(0)), &c, &e, &k, &u) != nil {
		return 0
	}
	ticks := func(f syscall.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) }
	return time.Duration((ticks(k) + ticks(u)) * 100)
}
