package proctree

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Parents returns the parent of every process, from one run of ps: the
// standard library cannot read macOS's process table.
func Parents() map[int]int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=")
	sysproc.NoWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return psParents(string(out))
}

// SessionMembers returns the processes in the session sid, other than sid
// itself, as the kernel lists them. Where it will not, they are taken to be
// sid's descendants: those whose parent has ended are not found then, and
// one that called setsid while its parent runs is.
func SessionMembers(sid int) []int {
	if members, err := sessionOf(sid); err == nil {
		return members
	}
	return descendants(sid, Parents())
}

// psParents reads the lines "pid ppid" of ps.
func psParents(out string) map[int]int {
	parents := map[int]int{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			parents[pid] = ppid
		}
	}
	return parents
}

// descendants is every process below root in parents, root left out.
func descendants(root int, parents map[int]int) []int {
	kids := map[int][]int{}
	for pid, ppid := range parents {
		if pid != ppid {
			kids[ppid] = append(kids[ppid], pid)
		}
	}
	var out []int
	for queue := kids[root]; len(queue) > 0 && len(out) < MaxProcs; queue = queue[1:] {
		out = append(out, queue[0])
		queue = append(queue, kids[queue[0]]...)
	}
	return out
}
