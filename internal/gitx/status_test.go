package gitx

import (
	"slices"
	"strings"
	"testing"
)

// The key follows each file a status line names: a name with spaces, both
// names of a rename, and a name git quoted for a character it would not
// print as it is.
func TestStatusNamesAreTheFilesALineNames(t *testing.T) {
	h := strings.Repeat("a", 40)
	for line, want := range map[string][]string{
		"1 .M N... 100644 100644 100644 " + h + " " + h + " a dir/a file.txt":         {"a dir/a file.txt"},
		"2 R. N... 100644 100644 100644 " + h + " " + h + " R100 new.txt\told.txt":    {"new.txt", "old.txt"},
		"u UU N... 100644 100644 100644 100644 " + h + " " + h + " " + h + " both.go": {"both.go"},
		`? "caf\303\251.txt"`: {"café.txt"},
		"# branch.oid " + h:   nil,
	} {
		got, ok := statusNames(line)
		if !ok || !slices.Equal(got, want) {
			t.Errorf("%q: %q %v, want %q", line, got, ok, want)
		}
	}
	if _, ok := statusNames(`? "unended`); ok {
		t.Error("a quoted name that does not end was read")
	}
}
