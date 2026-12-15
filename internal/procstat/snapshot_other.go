//go:build !darwin

package procstat

// snapshot is the process table's parent links, and a reader of one process.
func snapshot() (map[int][]int, func(int) (Metric, bool)) { return Children(), Read }
