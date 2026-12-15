package memguard

import (
	"errors"
	"os"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// machine is a computer with free memory and sessions of the sizes used.
type machine struct {
	free    uint64
	freeErr error
	used    map[int]uint64
}

func (m machine) Free() (uint64, error) { return m.free, m.freeErr }

func (m machine) Used(pids []int) []uint64 {
	out := make([]uint64, len(pids))
	for i, p := range pids {
		out[i] = m.used[p]
	}
	return out
}

const mb = 1 << 20

func asked(t *testing.T, err error) string {
	t.Helper()
	var pe *proto.Error
	if !errors.As(err, &pe) || pe.Code != proto.CodeLowMemory {
		t.Fatalf("not asked: %v", err)
	}
	return pe.Message
}

// The question says what is free and what a session takes, the median of
// those running, and comes only when the start would leave under 1.5 GB.
func TestAStartThatLeavesTooLittleFreeIsAskedAbout(t *testing.T) {
	m := machine{free: 1900 * mb, used: map[int]uint64{1: 300 * mb, 2: 700 * mb, 3: 500 * mb, 4: 0}}
	g := New(m, func() bool { return true })
	got := asked(t, g.BeforeStart([]int{1, 2, 3, 4}))
	if want := "This computer has 1.9 GB free. Each Claude Code session uses about 500 MB."; got != want {
		t.Errorf("%q", got)
	}
	m.free = 2036 * mb // 500 MB leaves 1.5 GB
	if err := New(m, func() bool { return true }).BeforeStart([]int{1, 2, 3}); err != nil {
		t.Errorf("asked with enough free: %v", err)
	}
}

// With no session to measure, one is taken to use 400 MB.
func TestASessionIsTakenToUse400MBWithNoneRunning(t *testing.T) {
	g := New(machine{free: 1800 * mb}, func() bool { return true })
	if got := asked(t, g.BeforeStart(nil)); got != "This computer has 1.8 GB free. Each Claude Code session uses about 400 MB." {
		t.Errorf("%q", got)
	}
	if err := New(machine{free: 1936 * mb}, func() bool { return true }).BeforeStart(nil); err != nil {
		t.Errorf("asked with 400 MB to spare over the reserve: %v", err)
	}
}

// Turned off, or with free memory unknown, nothing is asked.
func TestNothingIsAskedWhenOffOrUnknown(t *testing.T) {
	low := machine{free: 100 * mb}
	if err := New(low, func() bool { return false }).BeforeStart(nil); err != nil {
		t.Errorf("asked when off: %v", err)
	}
	if err := New(machine{freeErr: errors.New("no")}, func() bool { return true }).BeforeStart(nil); err != nil {
		t.Errorf("asked with free memory unknown: %v", err)
	}
}

// An even number of sessions takes the middle two's mean.
func TestTheMedianOfAnEvenNumberIsTheMiddlePairsMean(t *testing.T) {
	g := New(machine{used: map[int]uint64{1: 200 * mb, 2: 400 * mb, 3: 600 * mb, 4: 2000 * mb}}, func() bool { return true })
	if got := g.perSession([]int{4, 1, 3, 2}); got != 500*mb {
		t.Errorf("%d MB", got/mb)
	}
}

// The guard reads this computer's free memory and a real process's, this
// one's. Read as zero, it would let every start through unasked.
func TestSystemReadsRealMemory(t *testing.T) {
	if free, err := (System{}).Free(); err != nil || free == 0 {
		t.Fatalf("free memory read as %d, %v", free, err)
	}
	if used := (System{}).Used([]int{os.Getpid()}); used[0] == 0 {
		t.Fatal("this process read as using no memory")
	}
}
