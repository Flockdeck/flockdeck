package proctree

import (
	"slices"
	"testing"
)

// A session's members on macOS are its leader's descendants, at any depth,
// and no one else's.
func TestDescendantsFromPS(t *testing.T) {
	parents := psParents("    1     0\n   10     1\n   11    10\n   12    11\n   20     1\nrubbish\n")
	got := descendants(10, parents)
	slices.Sort(got)
	if !slices.Equal(got, []int{11, 12}) {
		t.Fatalf("the descendants of 10 are %v, want [11 12]", got)
	}
}
