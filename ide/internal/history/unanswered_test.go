package history

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// The committed version of a file that git did not give, as at its deadline
// on a loaded machine, is an error, which the book logs: it was taken for a
// file with none, so the book's first version of it was the edit. A folder
// with no commit yet has none and no error. Not parallel: the hook is the
// process's.
func TestCommittedGitDidNotGiveIsAnError(t *testing.T) {
	root := t.TempDir()
	gittest.Run(t, root, "init", "-q", "-b", "main")
	if got, err := (Checkouts{}).Committed(root, []string{"a.txt"}); err != nil || len(got) != 0 {
		t.Fatalf("no commit yet: %v, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, root, "add", "-A")
	gittest.Run(t, root, "commit", "-qm", "a")

	restore := gitx.Intercept(func(_ context.Context, args []string) error {
		if slices.Contains(args, "ls-tree") {
			return context.DeadlineExceeded
		}
		return nil
	})
	t.Cleanup(restore)
	if got, err := (Checkouts{}).Committed(root, []string{"a.txt"}); err == nil {
		t.Fatalf("committed versions git did not give are %v and no error", got)
	}
}
