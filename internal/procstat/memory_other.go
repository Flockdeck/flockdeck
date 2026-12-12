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

// TreesMemory is TreeMemory of each of pids, from one look at the process
// table.
func TreesMemory(pids []int) []uint64 {
	kids := Children()
	out := make([]uint64, len(pids))
	for i, pid := range pids {
		for _, m := range Tree(pid, kids, Read) {
			out[i] += m.RSS
		}
	}
	return out
}
