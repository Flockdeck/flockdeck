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
	// The file taken whole is clean after: the checkout's index has what was
	// committed, and git status shows neither a staged undo nor a change.
	if st := git(t, work, "status", "--porcelain", "--", "whole.txt"); st != "" {
		t.Errorf("whole.txt after the commit: %q", st)
	}
	// Only other.txt is staged (above), and only f.txt's unstaged hunk is left.
	if unstaged := git(t, work, "diff", "--name-only"); unstaged != "f.txt" {
		t.Errorf("unstaged after the commit: %q", unstaged)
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

// A commit of what is staged that git refuses leaves the checkout's index as
// it was: a chosen file with nothing staged is not left staged.
func TestARefusedCommitOfWhatIsStagedLeavesTheIndexAsItWas(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "whole.txt", "one\n")
	commitAll(t, work, "file")
	twoHunks(t, work, "f.txt")
	if err := hunk(t, work, "f.txt", proto.HunkStage, Unstaged, 0); err != nil {
		t.Fatal(err)
	}
	write(t, work, "whole.txt", "two\n")
	write(t, work, ".git/hooks/pre-commit", "#!/bin/sh\nexit 1\n")
	// git runs a hook only if it is executable, except on Windows.
	if err := os.Chmod(filepath.Join(work, ".git", "hooks", "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := git(t, work, "diff", "--cached")
	if _, err := CommitStaged(ctx, work, []string{"f.txt", "whole.txt"}, "refused", "", false); err == nil {
		t.Fatal("the hook's refusal was not reported")
	}
	if after := git(t, work, "diff", "--cached"); after != before {
		t.Errorf("staged before:\n%s\nafter:\n%s", before, after)
	}
}

// A host stopped in the middle of a commit of what is staged, as by a kill
// or a power cut, leaves the checkout's index agreeing with what git has
// committed: once git has committed, a chosen file taken whole is not left
// reading as staged back to what it was, which a next commit would undo.
// Stopped before, it is left staged and nothing is committed.
//
// Not parallel: it sets stopAt, which the parallel tests run past after it.
func TestACommitOfWhatIsStagedStoppedMidwayLeavesAnIndexThatAgrees(t *testing.T) {
	type stop struct{}
	for _, step := range []string{"staged", "committed"} {
		t.Run(step, func(t *testing.T) {
			work, _ := repos(t)
			write(t, work, "whole.txt", "one\n")
			commitAll(t, work, "file")
			twoHunks(t, work, "f.txt")
			if err := hunk(t, work, "f.txt", proto.HunkStage, Unstaged, 0); err != nil {
				t.Fatal(err)
			}
			write(t, work, "whole.txt", "two\n")
			head := git(t, work, "rev-parse", "HEAD")
			stopAt = func(at string) {
				if at == step {
					panic(stop{})
				}
			}
			t.Cleanup(func() { stopAt = func(string) {} })
			func() {
				defer func() {
					if _, ok := recover().(stop); !ok {
						t.Fatalf("the commit did not reach %s", step)
					}
				}()
				_, _ = CommitStaged(ctx, work, []string{"f.txt", "whole.txt"}, "stopped", "", false)
			}()
			moved := git(t, work, "rev-parse", "HEAD") != head
			if moved != (step == "committed") {
				t.Fatalf("stopped at %s, the branch moved: %t", step, moved)
			}
			st := git(t, work, "status", "--porcelain", "--", "whole.txt")
			switch step {
			case "staged":
				if st != "M  whole.txt" {
					t.Errorf("whole.txt before the commit: %q, not staged whole", st)
				}
			case "committed":
				if st != "" {
					t.Errorf("whole.txt after the commit: %q, not clean", st)
				}
			}
		})
	}
}
