package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A commit of what is staged takes the staged hunk of a partly staged file
// and leaves its unstaged change in the working tree, unstaged.
func TestACommitOfWhatIsStagedTakesOnlyTheStagedHunk(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	twoHunks(t, work, "f.txt")
	if err := hunk(t, work, "f.txt", proto.HunkStage, Unstaged, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitStaged(ctx, work, []string{"f.txt"}, "first line", "", false); err != nil {
		t.Fatal(err)
	}
	committed := git(t, work, "show", "HEAD:f.txt")
	if !strings.HasPrefix(committed, "FIRST\n") || strings.Contains(committed, "LAST") {
		t.Errorf("committed:\n%s", committed)
	}
	disk, _ := os.ReadFile(filepath.Join(work, "f.txt"))
	if !strings.HasPrefix(string(disk), "FIRST\n") || !strings.Contains(string(disk), "LAST") {
		t.Errorf("the working tree is:\n%s", disk)
	}
	if staged, unstaged := diffOf(t, work, "f.txt", Staged).Diff, diffOf(t, work, "f.txt", Unstaged).Diff; staged != "" || !strings.Contains(unstaged, "+LAST") || strings.Contains(unstaged, "FIRST") {
		t.Errorf("after the commit, staged:\n%s\nunstaged:\n%s", staged, unstaged)
	}
	// Commit, as before, takes the file whole.
	if _, err := Commit(ctx, work, []string{"f.txt"}, "the rest", ""); err != nil {
		t.Fatal(err)
	}
	if committed := git(t, work, "show", "HEAD:f.txt"); !strings.Contains(committed, "LAST") {
		t.Errorf("a plain commit left out:\n%s", committed)
	}
}

// What else is staged stays staged and out of the commit, and a chosen file
// with nothing staged goes whole.
func TestACommitOfWhatIsStagedLeavesOtherStagedFilesStaged(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "other.txt", "one\n")
	write(t, work, "whole.txt", "one\n")
	commitAll(t, work, "files")
	twoHunks(t, work, "f.txt")
	if err := hunk(t, work, "f.txt", proto.HunkStage, Unstaged, 1); err != nil {
		t.Fatal(err)
	}
	write(t, work, "other.txt", "two\n")
	git(t, work, "add", "other.txt")
	write(t, work, "whole.txt", "two\n")
	if _, err := CommitStaged(ctx, work, []string{"f.txt", "whole.txt"}, "chosen", "", false); err != nil {
		t.Fatal(err)
	}
	changed := strings.Fields(git(t, work, "show", "--name-only", "--format=", "HEAD"))
	if strings.Join(changed, " ") != "f.txt whole.txt" {
		t.Errorf("the commit changed %v", changed)
	}
	if committed := git(t, work, "show", "HEAD:f.txt"); strings.Contains(committed, "FIRST") || !strings.Contains(committed, "LAST") {
		t.Errorf("committed:\n%s", committed)
	}
	if got := git(t, work, "show", "HEAD:whole.txt"); got != "two" {
		t.Errorf("whole.txt committed as %q", got)
	}
	if staged := git(t, work, "diff", "--cached", "--name-only"); staged != "other.txt" {
		t.Errorf("staged after the commit: %q", staged)
	}
}

// An amend of what is staged replaces the last commit with its files and the
// staged hunk.
func TestAnAmendOfWhatIsStagedKeepsTheUnstagedChange(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	twoHunks(t, work, "f.txt")
	head := git(t, work, "rev-parse", "HEAD")
	if err := hunk(t, work, "f.txt", proto.HunkStage, Unstaged, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitStaged(ctx, work, []string{"f.txt"}, "twenty lines, first changed", head, true); err != nil {
		t.Fatal(err)
	}
	if parent := git(t, work, "rev-parse", "HEAD^"); parent != git(t, work, "rev-parse", head+"^") {
		t.Error("the amend did not replace the last commit")
	}
	if committed := git(t, work, "show", "HEAD:f.txt"); !strings.HasPrefix(committed, "FIRST\n") || strings.Contains(committed, "LAST") {
		t.Errorf("committed:\n%s", committed)
	}
}
