package procstat

import (
	"strconv"
	"strings"
)

// psTreeKB is the resident memory of pid and its descendants, in KB, from the
// lines "pid ppid rss" of ps.
func psTreeKB(out string, pid int) uint64 {
	kids, rss := map[int][]int{}, map[int]uint64{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		p, err1 := strconv.Atoi(f[0])
		parent, err2 := strconv.Atoi(f[1])
		kb, err3 := strconv.ParseUint(f[2], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || p == parent {
			continue
		}
		rss[p] = kb
		kids[parent] = append(kids[parent], p)
	}
	if _, ok := rss[pid]; !ok {
		return 0
	}
	var total uint64
	seen := map[int]bool{}
	for queue := []int{pid}; len(queue) > 0; queue = queue[1:] {
		if p := queue[0]; !seen[p] {
			seen[p] = true
			total += rss[p]
			queue = append(queue, kids[p]...)
		}
	}
	return total
}
