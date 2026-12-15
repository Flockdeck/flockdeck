package claude

import (
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/procstat"
)

// Figures are read only when a client asks, which it does while it shows them:
// with no viewer nothing is sampled.

const (
	// A call sooner than this after the last gets the same figures.
	minSample = time.Second
	// A longer gap says nothing about what is happening now.
	maxSample = 10 * time.Second
)

type sampler struct {
	mu   sync.Mutex
	at   time.Time
	cpu  map[int]procstat.Metric // by process id, at the last sample
	last []proto.SessionStats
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
	pids := make([]int, 0, len(running))
	for _, pid := range running {
		pids = append(pids, pid)
	}
	trees := procstat.Trees(pids)
	seen := map[int]procstat.Metric{}
	list := []proto.SessionStats{}
	for id, pid := range running {
		procs := trees[pid]
		if len(procs) == 0 {
			continue
		}
		s := proto.SessionStats{ID: id, Processes: len(procs)}
		var used time.Duration
		measured := false
		for p, now := range procs {
			s.Memory += int64(now.RSS)
			if before, ok := m.stats.cpu[p]; ok && before.Started == now.Started {
				used += now.CPU - before.CPU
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
