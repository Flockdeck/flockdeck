//go:build !windows

package main

import "os"

// openHandles is how many files this process holds open, or -1.
func openHandles() int {
	for _, dir := range []string{"/proc/self/fd", "/dev/fd"} {
		if fds, err := os.ReadDir(dir); err == nil {
			return len(fds)
		}
	}
	return -1
}
