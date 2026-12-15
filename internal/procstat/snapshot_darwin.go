package procstat

import (
	"context"
	"os/exec"
	"time"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// snapshot is the process table's parent links, and a reader of one process,
// from one run of ps: the standard library cannot read macOS's process table.
func snapshot() (map[int][]int, func(int) (Metric, bool)) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=,rss=,time=,etime=")
	sysproc.NoWindow(cmd)
	table, err := cmd.Output()
	if err != nil {
		return nil, func(int) (Metric, bool) { return Metric{}, false }
	}
	kids, procs := psSnapshot(string(table), time.Now())
	return kids, func(pid int) (Metric, bool) {
		m, ok := procs[pid]
		return m, ok
	}
}
