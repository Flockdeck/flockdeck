package procstat

import (
	"testing"
	"time"
)

func TestTreeMemoryFromPS(t *testing.T) {
	out := "    1     0   100\n   10     1  2000\n   11    10  3000\n   12    11     4\n   20     1  9999\nrubbish\n"
	if got := psTreeKB(out, 10); got != 5004 {
		t.Fatalf("%d", got)
	}
	if got := psTreeKB(out, 99); got != 0 {
		t.Fatalf("%d", got)
	}
}

// macOS's ps gives the CPU time as minutes past 59 with hundredths, and the
// age with days and hours; a tree read from it starts at the root.
func TestTreesFromPS(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	out := "  1     0   100   12:34.50  2-03:04:05\n" +
		" 10     1  2000  125:00.00     01:00:00\n" +
		" 11    10     4    0:00.25        00:05\n" +
		"rubbish\n"
	kids, procs := psSnapshot(out, now)
	want := Metric{CPU: 125 * time.Minute, RSS: 2000 << 10, Started: 1_000_000 - 3600}
	if procs[10] != want {
		t.Errorf("process 10 is %+v, want %+v", procs[10], want)
	}
	if got := procs[1].Started; got != 1_000_000-(2*86400+3*3600+4*60+5) {
		t.Errorf("process 1 started at %d", got)
	}
	if got := procs[11].CPU; got != 250*time.Millisecond {
		t.Errorf("process 11 used %v", got)
	}
	read := func(pid int) (Metric, bool) { m, ok := procs[pid]; return m, ok }
	if tree := Tree(10, kids, read); len(tree) != 2 {
		t.Errorf("the tree of 10 is %v, want 10 and 11", tree)
	}
}
