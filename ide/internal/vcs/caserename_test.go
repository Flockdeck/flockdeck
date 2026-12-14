package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// caseBlind says whether dir's file system finds a name in another case.
func caseBlind(t *testing.T, dir string) bool {
	t.Helper()
	write(t, dir, "probe.txt", "")
	_, err := os.Stat(filepath.Join(dir, "PROBE.txt"))
	os.Remove(filepath.Join(dir, "probe.txt"))
	return err == nil
}

// A rename that changes only the case of a name is committed. git commit
// --only refused it as an alias of the old name, so the index is committed,
// and only when nothing else is staged.
func TestACaseOnlyRenameIsCommitted(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	if !caseBlind(t, work) {
		t.Skip("the file system tells names apart by case")
	}
	git(t, work, "mv", "a.txt", "A.txt")
	write(t, work, "old name.txt", "staged too\n")
	git(t, work, "add", "old name.txt")
	_, err := Commit(ctx, work, []string{"A.txt"}, "case", "")
	if pe := code(t, err, proto.CodeConflict); !strings.Contains(pe.Message, "old name.txt") {
		t.Fatal(pe)
	}
	git(t, work, "reset", "-q", "--", "old name.txt")
	if _, err := Commit(ctx, work, []string{"A.txt"}, "case", ""); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "ls-tree", "--name-only", "HEAD"); got != "A.txt\nold name.txt" {
		t.Fatalf("the commit has %q", got)
	}
	if !strings.Contains(git(t, work, "status", "--porcelain"), "old name.txt") {
		t.Fatal("a file not chosen was committed")
	}
}
