package vcs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// twoHunks commits a file of 20 lines under dir and changes its first and last
// lines, which a diff shows as two hunks.
func twoHunks(t *testing.T, work, path string) {
	t.Helper()
	var lines []string
	for i := range 20 {
		lines = append(lines, "line "+string(rune('a'+i)))
	}
	write(t, work, path, strings.Join(lines, "\n")+"\n")
	commitAll(t, work, "twenty lines")
	lines[0], lines[19] = "FIRST", "LAST"
	write(t, work, path, strings.Join(lines, "\n")+"\n")
}

func diffOf(t *testing.T, dir, path string, side Side) proto.DiffResult {
	t.Helper()
	d, err := Diff(ctx, dir, path, side)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func hunk(t *testing.T, dir, path string, action proto.HunkAction, side Side, n int) error {
	t.Helper()
	return ApplyHunk(ctx, dir, proto.HunkParams{PathParams: proto.PathParams{Path: path}, Action: action, Hunk: n, Version: diffOf(t, dir, path, side).Version})
}

func TestStageUnstageAndRevertOneHunk(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	twoHunks(t, work, "f.txt")
	if err := hunk(t, work, "f.txt", proto.HunkStage, Unstaged, 0); err != nil {
		t.Fatal(err)
	}
	staged, unstaged := diffOf(t, work, "f.txt", Staged).Diff, diffOf(t, work, "f.txt", Unstaged).Diff
	if !strings.Contains(staged, "+FIRST") || strings.Contains(staged, "+LAST") || strings.Contains(unstaged, "+FIRST") || !strings.Contains(unstaged, "+LAST") {
		t.Fatalf("after staging the first hunk, staged:\n%s\nunstaged:\n%s", staged, unstaged)
	}

	if err := hunk(t, work, "f.txt", proto.HunkRevert, Unstaged, 0); err != nil {
		t.Fatal(err)
	}
	disk, _ := os.ReadFile(filepath.Join(work, "f.txt"))
	if !strings.HasPrefix(string(disk), "FIRST\n") || strings.Contains(string(disk), "LAST") {
		t.Errorf("after reverting the last hunk the file is:\n%s", disk)
	}

	if err := hunk(t, work, "f.txt", proto.HunkUnstage, Staged, 0); err != nil {
		t.Fatal(err)
	}
	if d := diffOf(t, work, "f.txt", Staged).Diff; d != "" {
		t.Errorf("still staged after unstaging:\n%s", d)
	}
	if d := diffOf(t, work, "f.txt", Unstaged).Diff; !strings.Contains(d, "+FIRST") {
		t.Errorf("unstaging lost the change on disk:\n%s", d)
	}
}

func TestAHunkOfAChangedDiffIsRefused(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	twoHunks(t, work, "f.txt")
	shown := diffOf(t, work, "f.txt", Unstaged).Version
	write(t, work, "f.txt", "rewritten\n")
	err := ApplyHunk(ctx, work, proto.HunkParams{PathParams: proto.PathParams{Path: "f.txt"}, Action: proto.HunkStage, Version: shown})
	code(t, err, proto.CodeConflict)
	if d := diffOf(t, work, "f.txt", Staged).Diff; d != "" {
		t.Errorf("a refused hunk staged:\n%s", d)
	}
}

func TestAHunkInASubfolderCheckout(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	twoHunks(t, work, "sub/f.txt")
	sub := filepath.Join(work, "sub")
	if err := hunk(t, sub, "f.txt", proto.HunkStage, Unstaged, 1); err != nil {
		t.Fatal(err)
	}
	if d := diffOf(t, sub, "f.txt", Staged).Diff; !strings.Contains(d, "+LAST") || strings.Contains(d, "+FIRST") {
		t.Errorf("staged in a subfolder:\n%s", d)
	}
}

func TestHunksThatCannotBeTakenApart(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	twoHunks(t, work, "f.txt")
	write(t, work, "new.txt", "fresh\n")
	git(t, work, "mv", "old name.txt", "renamed.txt")
	for _, c := range []struct {
		name   string
		path   string
		action proto.HunkAction
		side   Side
		n      int
		want   proto.Code
	}{
		{"an untracked file", "new.txt", proto.HunkStage, Unstaged, 0, proto.CodeInvalid},
		{"a staged rename", "renamed.txt", proto.HunkUnstage, Staged, 0, proto.CodeInvalid},
		{"a hunk past the last", "f.txt", proto.HunkStage, Unstaged, 2, proto.CodeInvalid},
		{"an unknown action", "f.txt", "drop", Unstaged, 0, proto.CodeInvalid},
		{"a file with no changes", "a.txt", proto.HunkStage, Unstaged, 0, proto.CodeConflict},
	} {
		code(t, hunk(t, work, c.path, c.action, c.side, c.n), c.want)
	}
}

func TestAHunkPatchKeepsItsFileHeadingAndNoNewlineMarker(t *testing.T) {
	t.Parallel()
	diff := "diff --git a/f b/f\nindex 1..2 100644\n--- a/f\n+++ b/f\n@@ -1 +1 @@\n-a\n+b\n@@ -9 +9 @@\n-y\n\\ No newline at end of file\n+z\n\\ No newline at end of file"
	got, ok := hunkPatch(diff, 1)
	want := "diff --git a/f b/f\nindex 1..2 100644\n--- a/f\n+++ b/f\n@@ -9 +9 @@\n-y\n\\ No newline at end of file\n+z\n\\ No newline at end of file\n"
	if !ok || got != want {
		t.Errorf("patch %q", got)
	}
	if _, ok := hunkPatch("Binary files a/f and b/f differ\n", 0); ok {
		t.Error("a patch was made of a binary diff")
	}
}

func lineHunk(t *testing.T, dir, path string, action proto.HunkAction, side Side, lines ...proto.DiffLine) error {
	t.Helper()
	return ApplyHunk(ctx, dir, proto.HunkParams{PathParams: proto.PathParams{Path: path}, Action: action, Version: diffOf(t, dir, path, side).Version, Lines: lines})
}

var (
	old = func(n int) proto.DiffLine { return proto.DiffLine{Side: proto.SideOld, Line: n} }
	now = func(n int) proto.DiffLine { return proto.DiffLine{Side: proto.SideNew, Line: n} }
)

// Picked lines of a hunk are staged, unstaged or reverted, and the rest stay
// as they were, each in its row.
func TestPickedLinesOfAHunkAreStagedUnstagedAndReverted(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "f.txt", "a\nb\nc\n")
	commitAll(t, work, "abc")
	write(t, work, "f.txt", "A\nB\nc\nd\n")

	if err := lineHunk(t, work, "f.txt", proto.HunkStage, Unstaged, old(1), now(1), now(4)); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "show", ":f.txt"); got != "A\nb\nc\nd" {
		t.Fatalf("staged %q", got)
	}
	if err := lineHunk(t, work, "f.txt", proto.HunkUnstage, Staged, now(4)); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "show", ":f.txt"); got != "A\nb\nc" {
		t.Fatalf("after unstaging d, staged %q", got)
	}
	// Not staged now: b to B, and d.
	if err := lineHunk(t, work, "f.txt", proto.HunkRevert, Unstaged, old(2), now(2)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, work, "f.txt"); got != "A\nb\nc\nd\n" {
		t.Errorf("after reverting B the file is %q", got)
	}
}

func TestALineThatIsNotAChangeOfTheHunkIsRefused(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	twoHunks(t, work, "f.txt")
	for _, l := range []proto.DiffLine{now(2), now(20), old(5)} {
		code(t, lineHunk(t, work, "f.txt", proto.HunkStage, Unstaged, l), proto.CodeInvalid)
	}
	if d := diffOf(t, work, "f.txt", Staged).Diff; d != "" {
		t.Errorf("staged:\n%s", d)
	}
}

// The last line, which has no newline, keeps its marker when it is kept as
// context and loses it when it is left out.
func TestALineWithNoNewlineIsPickedOrLeftWithItsMarker(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "f.txt", "a\nb")
	commitAll(t, work, "no newline")
	write(t, work, "f.txt", "A\nB")
	if err := lineHunk(t, work, "f.txt", proto.HunkStage, Unstaged, old(1), now(1)); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "cat-file", "blob", ":f.txt"); got != "A\nb" {
		t.Errorf("staged %q", got)
	}
}

// Taking a hunk checks the file changed by hashing it before and after,
// which takes little memory however large the file: and still tells a file
// gone from an empty one.
func TestAHunksFileIsHashedInPieces(t *testing.T) {
	// Not parallel: allocated counts the whole process, so tests running
	// alongside would be counted too.
	work, _ := repos(t)
	ctx := context.Background()
	bigFile(t, filepath.Join(work, "big.bin"))
	var err error
	if took := allocated(func() { _, err = fileState(ctx, work, "big.bin") }); took > bigSize/16 {
		t.Errorf("checking a %d MB file took %d MB", bigSize>>20, took>>20)
	}
	if err != nil {
		t.Fatal(err)
	}
	gone, err := fileState(ctx, work, "none.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "none.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, err := fileState(ctx, work, "none.txt"); err != nil || empty == gone {
		t.Errorf("an empty file reads as one that is not there: %q, %v", empty, err)
	}
}
