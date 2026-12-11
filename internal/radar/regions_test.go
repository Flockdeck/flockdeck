package radar

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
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

// A side is cut at maxSideText however its text comes: one long line, as a
// minified file has, is cut too, and on a whole character.
func TestASideOfOneLongLineIsCut(t *testing.T) {
	long := strings.Repeat("é", 50<<10) // 100 KB, two bytes a character
	got := markedRegions("min.js", "<<<<<<< ours\n"+long+"\n=======\nshort\n>>>>>>> theirs\n")
	if len(got) != 1 {
		t.Fatalf("%d regions", len(got))
	}
	if n := len(got[0].Ours); n > maxSideText || n < maxSideText-4 {
		t.Fatalf("ours kept %d bytes", n)
	}
	if !utf8.ValidString(got[0].Ours) {
		t.Fatal("ours was cut inside a character")
	}
	if got[0].Theirs != "short\n" {
		t.Fatalf("theirs %q", got[0].Theirs)
	}
}

// A side whose bytes are not UTF-8 to begin with is cut at the limit, not
// emptied.
func TestASideThatIsNotUTF8IsCutNotEmptied(t *testing.T) {
	got := markedRegions("b", "<<<<<<< ours\n"+strings.Repeat("\xff", 5000)+"\n=======\nx\n>>>>>>> theirs\n")
	if len(got) != 1 || len(got[0].Ours) != maxSideText {
		t.Fatalf("%d regions, ours %d bytes", len(got), len(got[0].Ours))
	}
}
