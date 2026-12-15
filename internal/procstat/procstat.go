// Package procstat reads what running processes use: one process's CPU time
// and memory, and the memory of a process with all its descendants. It only
// reads; proctree starts and ends process trees.
package procstat

import (
	"time"

	"github.com/jmwri/flockdeck/internal/proctree"
)

// Metric is what one process has used.
type Metric struct {
	CPU     time.Duration // used since it started
	RSS     uint64
	Started uint64 // only comparable with another from this machine
}

// Tree is the process pid and its descendants, each as read gives it. A child
// older than its recorded parent is another process's, whose id has been
// reused.
func Tree(pid int, kids map[int][]int, read func(int) (Metric, bool)) map[int]Metric {
	out := map[int]Metric{}
	root, ok := read(pid)
	if !ok {
		return out
	}
	out[pid] = root
	for queue := []int{pid}; len(queue) > 0 && len(out) < proctree.MaxProcs; queue = queue[1:] {
		for _, kid := range kids[queue[0]] {
			if _, seen := out[kid]; seen {
				continue
			}
			if m, ok := read(kid); ok && m.Started >= out[queue[0]].Started {
				out[kid] = m
				queue = append(queue, kid)
			}
		}
	}
	return out
}

// Children maps each running process to the processes it started.
func Children() map[int][]int {
	kids := map[int][]int{}
	for pid, parent := range proctree.Parents() {
		if parent > 0 && parent != pid {
			kids[parent] = append(kids[parent], pid)
		}
	}
	return kids
}

// Trees is Tree of each of roots, from one look at the process table.
func Trees(roots []int) map[int]map[int]Metric {
	kids, read := snapshot()
	trees := make(map[int]map[int]Metric, len(roots))
	for _, root := range roots {
		trees[root] = Tree(root, kids, read)
	}
	return trees
}
