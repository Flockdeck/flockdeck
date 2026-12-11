package radar

import (
	"reflect"
	"testing"
)

// The regions are read from git's markers in each style git writes: with the
// common ancestor's part (diff3, zdiff3) or without, and with CRLF lines.
// A region's line counts only the first side's lines.
func TestRegionsAreReadFromTheMarkers(t *testing.T) {
	text := "top\r\n<<<<<<< ours\r\nmine\r\n||||||| base\r\nold\r\n=======\r\nyours\r\n>>>>>>> theirs\r\nmiddle\n<<<<<<< ours\nA\nB\n=======\nC\n>>>>>>> theirs\nend\n"
	want := []Region{
		{Path: "f", Line: 2, Ours: "mine\n", Theirs: "yours\n"},
		{Path: "f", Line: 4, Ours: "A\nB\n", Theirs: "C\n"},
	}
	if got := markedRegions("f", text); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if got := markedRegions("f", "no markers\n"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}
