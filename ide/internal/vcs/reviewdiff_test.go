package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A diff over the cap keeps the hunks of the first files and lists the rest
// with their counts, cut, rather than nothing at all.
func TestALargeBranchDiffIsCutFileByFile(t *testing.T) {
	t.Parallel()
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

// A lockfile is listed with its counts but no hunks, so a large one does not
// use up the patch and leave the files after it cut.
func TestALockfileSpendsNoneOfTheBranchDiff(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "a.txt", "before\n")
	write(t, side, "web/package-lock.json", strings.Repeat("a line of the lockfile\n", 20000))
	write(t, side, "web/src.txt", "after\n")
	commitAll(t, side, "agent")

	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.Diff, "package-lock") || !strings.Contains(s.Diff, "+before") || !strings.Contains(s.Diff, "+after") {
		t.Fatalf("the diff holds\n%.300s", s.Diff)
	}
	got := map[string]proto.ReviewFile{}
	for _, f := range s.DiffFiles {
		got[f.Path] = f
	}
	if l := got["web/package-lock.json"]; !l.Generated || l.Cut || l.Added != 20000 {
		t.Errorf("lockfile %+v", l)
	}
	if f := got["web/src.txt"]; f.Generated || f.Cut {
		t.Errorf("web/src.txt %+v", f)
	}
}

func TestGeneratedFilesAreKnownByName(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"go.sum": true, "web/yarn.lock": true, "dist/app.min.js": true, "api/v1/user.pb.go": true, "app.js.map": true,
		"go.mod": false, "src/lock.go": false, "package.json": false, "notes/yarn.lock.md": false,
	} {
		if generated(path) != want {
			t.Errorf("generated(%q) = %v", path, !want)
		}
	}
}

// The agent's uncommitted work is its own diff, against HEAD, without
// Flockdeck's state folder.
func TestTheBranchDiffShowsWorkNotCommittedYet(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

// A renamed file is one file with its old name, its hunks its own, whatever
// diff.renames says: the counts and the patch find renames alike.
func TestARenamedFileIsOneFileOfTheReviewDiff(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "n.txt", twenty(nil))
	commitAll(t, main, "twenty")
	git(t, main, "config", "diff.renames", "false")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	git(t, side, "mv", "n.txt", "moved.txt")
	write(t, side, "moved.txt", twenty(map[int]string{15: "fifteen by the agent"}))
	write(t, side, "b.txt", "added\n")
	commitAll(t, side, "agent")

	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.DiffFiles) != 2 {
		t.Fatalf("files %+v", s.DiffFiles)
	}
	for _, f := range s.DiffFiles {
		if f.Cut {
			t.Fatalf("%s was cut: the counts and the patch disagree", f.Path)
		}
	}
	if m := s.DiffFiles[1]; m.Path != "moved.txt" || m.From != "n.txt" || m.Added != 1 || !strings.Contains(s.Diff, "rename to moved.txt") {
		t.Fatalf("moved.txt %+v\n%s", m, s.Diff)
	}
}

// When the agent's worktree has config that would run a program on a read of
// its files, only its uncommitted work is left out, saying why: the branch's
// diff, and so the merge, still go ahead.
func TestUncommittedWorkIsLeftOutWhenItsReadWouldRunAProgram(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	git(t, main, "config", "extensions.worktreeConfig", "true")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "b.txt", "committed\n")
	commitAll(t, side, "agent")
	write(t, side, "a.txt", "not committed\n")
	git(t, side, "config", "--worktree", "filter.x.clean", "cat")

	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Diff, "+committed") || s.Uncommitted != "" || len(s.UncommittedFiles) != 0 || !strings.Contains(s.UncommittedHidden, "filter.x.clean") {
		t.Fatalf("diff %q, uncommitted %q, hidden %q", s.Diff, s.Uncommitted, s.UncommittedHidden)
	}
}

// Reading the agent's worktree leaves its index alone: a refresh of stale
// stat data would take index.lock under the agent's own git commands.
func TestThePreviewDoesNotWriteTheAgentsIndex(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "b.txt", "committed\n")
	commitAll(t, side, "agent")
	index := strings.TrimSpace(git(t, side, "rev-parse", "--git-path", "index"))
	if !filepath.IsAbs(index) {
		index = filepath.Join(side, index)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(side, "b.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	s, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(index); string(after) != string(before) {
		t.Fatal("the preview wrote the agent's index")
	}
	// Its stat data changed, its content did not: it is not work in progress.
	if len(s.UncommittedFiles) != 0 || s.Uncommitted != "" {
		t.Fatalf("an unchanged file is listed: %+v", s.UncommittedFiles)
	}
}

// A file's patch is a slice of the diff, not built up line by line: a long
// patch of short lines costs no copy of each line.
func TestChunksAreSlicesOfThePatch(t *testing.T) {
	text := "diff --git a/m b/m\n@@ -1,25000 +1,25000 @@\n" + strings.Repeat("+x\n", 25000) + "diff --git a/n b/n\n@@ -1 +1 @@\n-p\n+q\n"
	if n := testing.AllocsPerRun(5, func() { fileChunks(text, false) }); n > 4 {
		t.Fatalf("%v allocations", n)
	}
	if c := fileChunks(text, false); len(c) != 2 || c[0]+c[1] != text {
		t.Fatal("the chunks are not the patch")
	}
}

// From a subfolder checkout, Flockdeck's state folder elsewhere in the same
// repository is left out too: the shield is asked from the repository's top.
func TestTheStateFolderIsLeftOutFromASubfolderCheckout(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "sub/a.txt", "a\n")
	commitAll(t, main, "sub")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "state/host.json", "{\"secret\": 1}\n")
	write(t, side, "sub/a.txt", "changed\n")
	commitAll(t, side, "agent")
	files.Protect(filepath.Join(side, "state"))
	defer files.Protect(filepath.Join(side, "nothing"))

	s, err := MergePreview(ctx, filepath.Join(side, "sub"), main)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.DiffFiles) != 1 || s.DiffFiles[0].Path != "sub/a.txt" || s.DiffFiles[0].Rel != "a.txt" || strings.Contains(s.Diff, "secret") {
		t.Fatalf("files %+v\n%s", s.DiffFiles, s.Diff)
	}
}

// A review that hides whitespace changes leaves out the files changed only in
// whitespace, committed or not, and pairs each file left with its own hunks.
func TestAReviewCanLeaveOutChangesOfWhitespaceAlone(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "b.txt", "x = 1\ny = 2\n")
	commitAll(t, main, "b")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "a.txt", "  one  \n")
	write(t, side, "b.txt", "x  =  1\ny = 3\n")
	commitAll(t, side, "agent")
	write(t, side, "old name.txt", "moved\n\tfile\nkeeps\nits\nlines\n")

	full, err := MergePreview(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	s, err := MergePreviewIgnoringSpace(ctx, side, main)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.DiffFiles) != 2 || len(full.UncommittedFiles) != 1 {
		t.Fatalf("all of them %+v / %+v", full.DiffFiles, full.UncommittedFiles)
	}
	if len(s.DiffFiles) != 1 || s.DiffFiles[0].Path != "b.txt" || s.DiffFiles[0].Added != 1 || len(s.UncommittedFiles) != 0 {
		t.Fatalf("files %+v / %+v", s.DiffFiles, s.UncommittedFiles)
	}
	if !strings.Contains(full.Diff, "+  one  ") || strings.Contains(s.Diff, "one") {
		t.Fatalf("a whitespace change is shown:\n%s", s.Diff)
	}
	if !strings.Contains(s.Diff, "+y = 3") || strings.Contains(s.Diff, "+x  =  1") {
		t.Fatalf("b.txt's real change, not its spacing:\n%s", s.Diff)
	}
	if strings.Contains(s.Uncommitted, "file") || !strings.Contains(full.Uncommitted, "file") {
		t.Fatalf("uncommitted:\n%s", s.Uncommitted)
	}
}
