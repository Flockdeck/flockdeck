package procstat

import (
	"context"
	"os/exec"
	"time"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// TreeMemory is the memory the process pid and its descendants hold now, or 0
// where it cannot be read. macOS has no way to walk the process table from the
// standard library, so ps is asked.
func TreeMemory(pid int) uint64 { return TreesMemory([]int{pid})[0] }

// TreesMemory is TreeMemory of each of pids, from one run of ps.
func TreesMemory(pids []int) []uint64 {
	out := make([]uint64, len(pids))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=,rss=")
	sysproc.NoWindow(cmd)
	table, err := cmd.Output()
	if err != nil {
		return out
	}
	for i, pid := range pids {
		out[i] = psTreeKB(string(table), pid) << 10
	}
	return out
}
