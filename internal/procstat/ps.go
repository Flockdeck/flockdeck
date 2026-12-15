package procstat

import (
	"strconv"
	"strings"
	"time"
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

// psSnapshot reads the lines "pid ppid rss time etime" of ps, taken at now:
// each process's parent links and what it has used. ps gives rss in KB, the
// CPU time as [[dd-]hh:]mm:ss.cc and the time since it started as
// [[dd-]hh:]mm:ss.
func psSnapshot(out string, now time.Time) (map[int][]int, map[int]Metric) {
	kids, procs := map[int][]int{}, map[int]Metric{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 5 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		parent, err2 := strconv.Atoi(f[1])
		kb, err3 := strconv.ParseUint(f[2], 10, 64)
		cpu, ok1 := psDuration(f[3])
		age, ok2 := psDuration(f[4])
		if err1 != nil || err2 != nil || err3 != nil || !ok1 || !ok2 {
			continue
		}
		procs[pid] = Metric{CPU: cpu, RSS: kb << 10, Started: uint64(max(now.Add(-age).Unix(), 0))}
		if parent > 0 && parent != pid {
			kids[parent] = append(kids[parent], pid)
		}
	}
	return kids, procs
}

// psDuration reads ps's [[dd-]hh:]mm:ss[.cc].
func psDuration(s string) (time.Duration, bool) {
	var days int64
	if d, rest, ok := strings.Cut(s, "-"); ok {
		n, err := strconv.ParseInt(d, 10, 64)
		if err != nil {
			return 0, false
		}
		days, s = n, rest
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	secs, err := strconv.ParseFloat(parts[len(parts)-1], 64)
	if err != nil || secs < 0 {
		return 0, false
	}
	total := time.Duration(days)*24*time.Hour + time.Duration(secs*float64(time.Second))
	unit := time.Minute
	for i := len(parts) - 2; i >= 0; i-- {
		n, err := strconv.ParseInt(parts[i], 10, 64)
		if err != nil || n < 0 {
			return 0, false
		}
		total += time.Duration(n) * unit
		unit *= 60
	}
	return total, true
}
