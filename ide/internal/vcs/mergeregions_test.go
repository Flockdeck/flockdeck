package vcs

import (
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// The preview of a merge names the regions that conflict, not only the
// files: where each is in the file as it is on the branch merged into, and
// what each side has there.
func TestAMergePreviewNamesTheConflictingRegions(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "ten.txt", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n")
	commitAll(t, main, "ten lines")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "ten.txt", "1\n2\nthree on the side\n4\n5\n6\n7\neight on the side\n9\n10\n")
	commitAll(t, side, "side")
	write(t, main, "ten.txt", "1\n2\nthree on main\n4\n5\n6\n7\neight on main\nnine on main\n10\n")
	commitAll(t, main, "main")

	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	want := []proto.ConflictRegion{
		{Path: "ten.txt", Line: 3, Ours: "three on main\n", Theirs: "three on the side\n"},
		{Path: "ten.txt", Line: 8, Ours: "eight on main\nnine on main\n", Theirs: "eight on the side\n9\n"},
	}
	if len(s.Regions) != len(want) {
		t.Fatalf("regions %+v", s.Regions)
	}
	for i, r := range s.Regions {
		if r != want[i] {
			t.Errorf("region %d: %+v, want %+v", i, r, want[i])
		}
	}
}
