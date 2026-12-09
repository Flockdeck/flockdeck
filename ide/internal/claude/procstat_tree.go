//go:build !darwin

package claude

// TreeMemory is the memory the process pid and its descendants hold now, or 0
// where it cannot be read.
func TreeMemory(pid int) uint64 {
	var total uint64
	for _, m := range tree(pid, children(), procMetrics) {
		total += m.rss
	}
	return total
}
