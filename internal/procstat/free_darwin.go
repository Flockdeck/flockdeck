package procstat

import (
	"context"
	"os/exec"
	"time"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Free is the memory a new program can have now, in bytes.
func Free() (uint64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/vm_stat")
	sysproc.NoWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	return vmStatFree(string(out))
}
