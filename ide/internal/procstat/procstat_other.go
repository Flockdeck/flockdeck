//go:build !windows

package procstat

import "os"

// threadHandles is how many open files each thread adds: none.
const threadHandles = 0

// Handles is how many files this process holds open, or -1.
func Handles() int {
	return entries("/proc/self/fd", "/dev/fd")
}

// Threads is how many threads this process has, or -1.
func Threads() int {
	return entries("/proc/self/task")
}

// entries counts the first of dirs that can be read.
func entries(dirs ...string) int {
	for _, dir := range dirs {
		if list, err := os.ReadDir(dir); err == nil {
			return len(list)
		}
	}
	return -1
}
