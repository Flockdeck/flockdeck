package radar

import (
	"reflect"
	"testing"
)

func TestParseConflicts(t *testing.T) {
	tree := "0123456789012345678901234567890123456789"
	got := parseConflicts(tree + "\x00src/a.go\x00b file.txt\x00src/a.go\x00")
	if want := []string{"src/a.go", "b file.txt"}; !reflect.DeepEqual(got, want) {
		t.Errorf("parseConflicts = %q, want %q", got, want)
	}
	if got := parseConflicts(tree + "\x00"); len(got) != 0 {
		t.Errorf("parseConflicts of a tree alone = %q", got)
	}
}

// merge-tree names the file in such a conflict as foo~<commit>.
func TestParseConflictsTakesOffTheCommitSuffix(t *testing.T) {
	tree := "0123456789012345678901234567890123456789"
	a, b := "aaaa", "bbbb"
	got := parseConflicts(tree+"\x00foo~"+a+"\x00dir/x~"+b+"\x00plain.go\x00foo\x00", a, b)
	if want := []string{"foo", "dir/x", "plain.go"}; !reflect.DeepEqual(got, want) {
		t.Errorf("parseConflicts = %q, want %q", got, want)
	}
}
