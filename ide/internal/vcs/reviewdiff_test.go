package vcs

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A diff over the cap keeps the hunks of the first files and lists the rest
// with their counts, cut, rather than nothing at all.
func TestALargeBranchDiffIsCutFileByFile(t *testing.T) {
	main, _ := repos(t)
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "a.txt", "one\nsmall change\n")
	write(t, side, "big.txt", strings.Repeat("a line of the big file\n", 20000))
	write(t, side, "c.txt", "after\n")
	commitAll(t, side, "agent")

	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Diff, "+small change") || strings.Contains(s.Diff, "big.txt") || strings.Contains(s.Diff, "c.txt") {
		t.Fatalf("the diff holds\n%.300s", s.Diff)
	}
	got := map[string]proto.ReviewFile{}
	for _, f := range s.DiffFiles {
		got[f.Path] = f
	}
	if a := got["a.txt"]; a.Cut || a.Added != 1 || a.Rel != "a.txt" {
		t.Errorf("a.txt %+v", a)
	}
	if b := got["big.txt"]; !b.Cut || b.Added != 20000 {
		t.Errorf("big.txt %+v", b)
	}
	if c := got["c.txt"]; !c.Cut || c.Added != 1 {
		t.Errorf("c.txt %+v", c)
	}
	if s.DiffCut {
		t.Error("the list was said to be cut")
	}
}

// The agent's uncommitted work is its own diff, against HEAD, without
// Flockdeck's state folder.
func TestTheBranchDiffShowsWorkNotCommittedYet(t *testing.T) {
	main, _ := repos(t)
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "state/host.json", "{}\n")
	write(t, side, "b.txt", "committed\n")
	commitAll(t, side, "agent")
	write(t, side, "a.txt", "not committed\n")
	write(t, side, "state/host.json", "{\"secret\": 1}\n")
	files.Protect(filepath.Join(side, "state"))
	defer files.Protect(filepath.Join(side, "nothing"))

	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Uncommitted, "+not committed") || strings.Contains(s.Uncommitted, "secret") || strings.Contains(s.Uncommitted, "b.txt") {
		t.Fatalf("uncommitted:\n%s", s.Uncommitted)
	}
	if len(s.UncommittedFiles) != 1 || s.UncommittedFiles[0].Path != "a.txt" {
		t.Fatalf("uncommitted files %+v", s.UncommittedFiles)
	}
	if strings.Contains(s.Diff, "state/") || strings.Contains(s.Diff, "not committed") || !strings.Contains(s.Diff, "+committed") {
		t.Fatalf("committed:\n%s", s.Diff)
	}
}

func TestNumstatAndChunksAreReadAsGitWritesThem(t *testing.T) {
	list := parseNumstat("1\t2\ta b.txt\x00-\t-\tpic.png\x003\t0\t\x00old.txt\x00new.txt\x004\t4\tpart", true)
	if len(list) != 3 || list[0].Path != "a b.txt" || list[0].Removed != 2 || !list[1].Binary || list[2].From != "old.txt" || list[2].Path != "new.txt" || list[2].Added != 3 {
		t.Fatalf("%+v", list)
	}
	text := "diff --git a/l b/l\ndeleted file\n@@ -1 +0,0 @@\n-x\ndiff --git a/l b/l\nnew file mode 120000\n@@ -0,0 +1 @@\n+y\ndiff --git a/m b/m\n@@ -1 +1 @@\n-p"
	chunks := fileChunks(text, true)
	if len(chunks) != 1 || !strings.Contains(chunks[0], "+y") {
		t.Fatalf("%q", chunks)
	}
	if len(fileChunks(text, false)) != 2 {
		t.Fatal("an uncut patch lost its last file")
	}
}
