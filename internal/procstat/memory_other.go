//go:build !darwin

package procstat

// TreeMemory is the memory the process pid and its descendants hold now, or 0
// where it cannot be read.
func TreeMemory(pid int) uint64 {
	var total uint64
	for _, m := range Tree(pid, Children(), Read) {
		total += m.RSS
	}
	return total
}
