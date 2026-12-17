package fakestart

import "testing"

// A folder gives Max starts and no more.
func TestAFolderGivesMaxStarts(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < Max; i++ {
		if !Claim(dir) {
			t.Fatalf("start %d refused", i+1)
		}
	}
	if Claim(dir) {
		t.Errorf("start %d allowed", Max+1)
	}
}
