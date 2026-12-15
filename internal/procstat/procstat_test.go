package procstat

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// A child that started before its recorded parent holds a reused id, and is
// not counted as the parent's.
func TestTreeLeavesOutAChildOlderThanItsParent(t *testing.T) {
	kids := map[int][]int{1: {2, 3}}
	read := func(pid int) (Metric, bool) {
		return Metric{Started: map[int]uint64{1: 10, 2: 11, 3: 5}[pid]}, true
	}
	if got := Tree(1, kids, read); len(got) != 2 {
		t.Errorf("an older child was counted: %v", got)
	}
}

// Trees reads a real process, this one, with the memory and CPU time it has
// used, on each platform Flockdeck runs on.
func TestTreesReadsThisProcess(t *testing.T) {
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skip("no process table on " + runtime.GOOS)
	}
	pid := os.Getpid()
	// Enough CPU time for ps, which counts hundredths, to show some.
	for start := time.Now(); time.Since(start) < 100*time.Millisecond; {
	}
	m, ok := Trees([]int{pid})[pid][pid]
	if !ok || m.RSS == 0 || m.CPU == 0 {
		t.Fatalf("this process read as %+v, %v", m, ok)
	}
	// The language servers' memory limit reads the same way.
	if TreeMemory(pid) == 0 {
		t.Fatal("this process's tree read as using no memory")
	}
}
