package procstat

// TreeMemory is the memory the process pid and its descendants hold now, or 0
// where it cannot be read.
func TreeMemory(pid int) uint64 { return TreesMemory([]int{pid})[0] }

// TreesMemory is TreeMemory of each of pids, from one look at the process
// table.
func TreesMemory(pids []int) []uint64 {
	trees := Trees(pids)
	out := make([]uint64, len(pids))
	for i, pid := range pids {
		for _, m := range trees[pid] {
			out[i] += m.RSS
		}
	}
	return out
}
