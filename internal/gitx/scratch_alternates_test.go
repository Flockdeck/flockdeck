package gitx

import "testing"

// The scratch store names the repository's objects in its alternates file,
// one folder a line: a name with a line break would name a second folder.
func TestAScratchRefusesAFolderWithALineBreak(t *testing.T) {
	if s, err := NewScratch("/repo\n/elsewhere/.git"); err == nil {
		_ = s.Close()
		t.Fatal("made a scratch store whose alternates name two folders")
	}
}
