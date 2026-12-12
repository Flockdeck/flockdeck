// Package memguard decides whether starting a Claude Code session would leave
// the computer short of memory, so that the user is asked first. It never
// refuses: a start the user confirms goes ahead.
package memguard

import (
	"fmt"
	"slices"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/procstat"
)

const (
	// Reserve is the free memory a start should leave.
	Reserve = 1536 << 20
	// Fallback is what a session is taken to use while none is running to
	// measure.
	Fallback = 400 << 20
)

// Machine is what the guard reads of the computer.
type Machine interface {
	// Free is the memory a new program can have now.
	Free() (uint64, error)
	// Used is the memory each of the process trees rooted at pids holds.
	Used(pids []int) []uint64
}

// Guard asks before a start that would leave less than Reserve free.
type Guard struct {
	machine Machine
	// on says whether to ask at all: the user's setting.
	on func() bool
}

// New returns a guard reading machine, asking while on says so.
func New(machine Machine, on func() bool) *Guard {
	return &Guard{machine: machine, on: on}
}

// BeforeStart is nil when a session may start beside the sessions whose
// processes are running, and otherwise the question to ask, as an error of
// code proto.CodeLowMemory. Free memory that cannot be read asks nothing.
func (g *Guard) BeforeStart(running []int) error {
	if !g.on() {
		return nil
	}
	free, err := g.machine.Free()
	if err != nil {
		return nil
	}
	each := g.perSession(running)
	if free >= each+Reserve {
		return nil
	}
	return api.Errorf(proto.CodeLowMemory, "This computer has %s GB free. Each Claude Code session uses about %d MB.", gigabytes(free), megabytes(each))
}

// perSession is the median memory of the running sessions' process trees,
// or Fallback with none to measure.
func (g *Guard) perSession(running []int) uint64 {
	var used []uint64
	for _, u := range g.machine.Used(running) {
		if u > 0 {
			used = append(used, u)
		}
	}
	if len(used) == 0 {
		return Fallback
	}
	slices.Sort(used)
	if n := len(used); n%2 == 0 {
		return (used[n/2-1] + used[n/2]) / 2
	}
	return used[len(used)/2]
}

// gigabytes is n in GB with one decimal.
func gigabytes(n uint64) string { return fmt.Sprintf("%.1f", float64(n)/(1<<30)) }

// megabytes is n in MB, to the nearest ten.
func megabytes(n uint64) uint64 { return (n + 5<<20) / (10 << 20) * 10 }

// System is the computer this runs on.
type System struct{}

func (System) Free() (uint64, error)    { return procstat.Free() }
func (System) Used(pids []int) []uint64 { return procstat.TreesMemory(pids) }
