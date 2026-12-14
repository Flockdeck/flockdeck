package vcs

import (
	"strings"
	"testing"
)

// A submodule side is written to the index by its id, which must be a whole
// object id of SHA-1 or SHA-256, not a prefix git would have to look up.
func TestASubmoduleSideIsTakenOnlyByAFullID(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]bool{
		strings.Repeat("a", 40): true,
		strings.Repeat("0", 64): true,
		strings.Repeat("a", 4):  false,
		strings.Repeat("a", 39): false,
		strings.Repeat("a", 41): false,
		strings.Repeat("a", 63): false,
		strings.Repeat("A", 40): false,
		"":                      false,
	} {
		if fullID.MatchString(id) != want {
			t.Errorf("%q: got %v", id, !want)
		}
	}
}
