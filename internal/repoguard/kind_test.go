package repoguard

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

// The headers of each kind of program are told apart from text that starts
// the same way.
func TestProgramsAreKnownByTheirHeaders(t *testing.T) {
	pe := make([]byte, 0x90)
	copy(pe, "MZ")
	binary.LittleEndian.PutUint32(pe[0x3c:], 0x80)
	copy(pe[0x80:], "PE\x00\x00")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"PE", pe, "Windows (PE)"},
		{"ELF", []byte("\x7fELF\x02\x01\x01"), "ELF"},
		{"Mach-O 64", []byte{0xcf, 0xfa, 0xed, 0xfe, 7, 0, 0, 1}, "Mach-O"},
		{"universal", []byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 2}, "Mach-O"},
		{"text starting MZ", []byte("MZ is a postcode area, and this is a long enough line of text to look at."), ""},
		{"Go source", []byte("package main\n"), ""},
		{"short", []byte("M"), ""},
	} {
		head := c.data[:min(len(c.data), 64)]
		if got := kindOf(head, bytes.NewReader(c.data)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// And this test's own build, whichever system it is.
	if programKind(self) == "" {
		t.Errorf("the test binary %s was not seen as a program", self)
	}
}
