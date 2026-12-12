//go:build !windows

package main

import (
	"os"
	"syscall"
	"time"
)

// waitExit waits at most limit for the process pid to end.
func waitExit(pid int, limit time.Duration) {
	p, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if p.Signal(syscall.Signal(0)) != nil {
			return
		}
	}
}
