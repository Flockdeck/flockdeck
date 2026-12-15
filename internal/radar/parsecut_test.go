package radar

import "testing"

// merge-tree's output, cut anywhere from none to all, as under load, parses
// without a panic.
func TestEveryCutOfMergeTreesOutputParses(t *testing.T) {
	out := "4b825dc642cb6eb9a060e54bf8d69288fbee4904\x00a.txt\x00dir~abc\x00\x00"
	for n := 0; n <= len(out); n++ {
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("cut to %d bytes: %v", n, p)
				}
			}()
			parseConflicts(out[:n], "abc")
		}()
	}
}
