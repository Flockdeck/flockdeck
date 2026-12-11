package procstat

import "testing"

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
