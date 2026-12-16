package main

import (
	"os"
	"time"

	"github.com/jmwri/flockdeck/internal/guard"
)

// waitExit waits at most limit for the process pid to end.
func waitExit(pid int, limit time.Duration) {
	p, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	ended := make(chan struct{})
	go func() {
		defer guard.Recover("waiting for a program to end")
		_, _ = p.Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(limit):
	}
}
