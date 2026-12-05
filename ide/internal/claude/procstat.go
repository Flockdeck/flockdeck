package claude

import (
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/proctree"
)

// Figures are read only when a client asks, which it does while it shows them:
// with no viewer nothing is sampled.

const (
	// A call sooner than this after the last gets the same figures.
	minSample = time.Second
	// A longer gap says nothing about what is happening now.
	maxSample = 10 * time.Second
)

type procMetric struct {
	cpu     time.Duration // used since it started
	rss     uint64
	started uint64 // only comparable with another from this machine
}

type sampler struct {
	mu   sync.Mutex
	at   time.Time
	cpu  map[int]procMetric // by process id, at the last sample
	last []proto.SessionStats
}

// tree is the process pid and its descendants. A child older than its recorded
// parent is another process's, whose id has been reused.
func tree(pid int, kids map[int][]int, read func(int) (procMetric, bool)) map[int]procMetric {
	out := map[int]procMetric{}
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
			if m, ok := read(kid); ok && m.started >= out[queue[0]].started {
				out[kid] = m
				queue = append(queue, kid)
			}
		}
	}
	return out
}

// Stats is what each running session's process tree is using.
func (m *Manager) Stats() proto.SessionStatsList {
	running := map[string]int{}
	for _, s := range m.List() {
		if s.PID != 0 && s.State != proto.StateExited {
			running[s.ID] = s.PID
		}
	}
	m.stats.mu.Lock()
	defer m.stats.mu.Unlock()
	now := time.Now()
	since := now.Sub(m.stats.at)
	if since < minSample && m.stats.last != nil {
		return proto.SessionStatsList{Stats: m.stats.last}
	}
	kids := map[int][]int{}
	for pid, parent := range proctree.Parents() {
		if parent > 0 && parent != pid {
			kids[parent] = append(kids[parent], pid)
		}
	}
	seen := map[int]procMetric{}
	list := []proto.SessionStats{}
	for id, pid := range running {
		procs := tree(pid, kids, procMetrics)
		if len(procs) == 0 {
			continue
		}
		s := proto.SessionStats{ID: id, Processes: len(procs)}
		var used time.Duration
		measured := false
		for p, now := range procs {
			s.Memory += int64(now.rss)
			if before, ok := m.stats.cpu[p]; ok && before.started == now.started {
				used += now.cpu - before.cpu
				measured = true
			}
			seen[p] = now
		}
		if measured && since <= maxSample {
			percent := int(100 * used / since)
			s.CPUPercent = &percent
		}
		list = append(list, s)
	}
	m.stats.at, m.stats.cpu, m.stats.last = now, seen, list
	return proto.SessionStatsList{Stats: list}
}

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
