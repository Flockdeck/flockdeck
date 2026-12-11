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
func TreeMemory(pid int) uint64 {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=,rss=")
	sysproc.NoWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	return psTreeKB(string(out), pid) << 10
}
