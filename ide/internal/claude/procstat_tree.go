//go:build !darwin

package claude

import "github.com/jmwri/flockdeck/internal/proctree"

// TreeMemory is the memory the process pid and its descendants hold now, or 0
// where it cannot be read.
func TreeMemory(pid int) uint64 {
	kids := map[int][]int{}
	for p, parent := range proctree.Parents() {
		if parent > 0 && parent != p {
			kids[parent] = append(kids[parent], p)
		}
	}
	var total uint64
	for _, m := range tree(pid, kids, procMetrics) {
		total += m.rss
	}
	return total
}
