package procstat

import "testing"

func TestTreeMemoryFromPS(t *testing.T) {
	out := "    1     0   100\n   10     1  2000\n   11    10  3000\n   12    11     4\n   20     1  9999\nrubbish\n"
	if got := psTreeKB(out, 10); got != 5004 {
		t.Fatalf("%d", got)
	}
	if got := psTreeKB(out, 99); got != 0 {
		t.Fatalf("%d", got)
	}
}
