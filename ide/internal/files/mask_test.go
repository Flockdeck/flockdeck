package files

import (
	"strings"
	"testing"
)

// A [ ] class matches one character of the class, or with ! or ^ one not of
// it and never a /; a [ with no ] is itself, and a class that is not one is
// refused with the glob named.
func TestAFileMaskClassMatchesOneCharacter(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		mask, path string
		in         bool
	}{
		{"log[0-9].txt", "log1.txt", true},
		{"log[0-9].txt", "logA.txt", false},
		{"log[0-9].txt", "log12.txt", false},
		{"log[!0-9].txt", "logA.txt", true},
		{"log[^0-9].txt", "log1.txt", false},
		{"a[!x]b", "a/b", false},
		{"[ab].go", "B.go", true},
		{"[]].md", "].md", true},
		{"x[.go", "x[.go", true},
		{"x[.go", "xa.go", false},
		{"cmd/[a-c]*/", "cmd/build/x.go", true},
		{"cmd/[a-c]*/", "cmd/run/x.go", false},
		{`[\]x`, `\x`, true},
		{"[.*]", "a", false},
	} {
		m, err := parseMask(c.mask)
		if err != nil {
			t.Fatalf("%q: %v", c.mask, err)
		}
		if got := !m.leavesOut(c.path); got != c.in {
			t.Errorf("%q takes %q: %v, want %v", c.mask, c.path, got, c.in)
		}
	}
	if _, err := parseMask("*.go, log[9-0]"); err == nil || !strings.Contains(err.Error(), `"log[9-0]"`) {
		t.Errorf("a backwards range: %v", err)
	}
}
