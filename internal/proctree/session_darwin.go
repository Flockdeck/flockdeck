package proctree

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// kernProcSession is KERN_PROC_SESSION of <sys/sysctl.h>: kern.proc filtered
// by the session of a process id. x/sys names no constant for it, and the
// kernel may register no name for it either, so the mib is kern.proc
// followed by it.
const kernProcSession = 3

// errUnfiltered is a kernel that answered with processes outside the session.
var errUnfiltered = errors.New("the kernel did not filter by session")

// sessionOf lists the session sid from the kernel, other than sid itself. A
// session's id outlives its leader, so what a closed pane's shell left
// running is found after the shell has gone.
//
// A kernel that ignored the filter would hand back every process, and End
// would kill them all; this process is in no pane's session, so finding it
// in the answer refuses the answer.
func sessionOf(sid int) ([]int, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc", kernProcSession, sid)
	if err != nil {
		return nil, err
	}
	self := os.Getpid()
	var out []int
	for _, p := range procs {
		pid := int(p.Proc.P_pid)
		if pid == self {
			return nil, errUnfiltered
		}
		if pid != sid {
			out = append(out, pid)
		}
	}
	return out, nil
}
