package spawn

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// What a folder has checked out, and the commits a helper made, that git did
// not give, as at its deadline on a loaded machine, are errors: a helper was
// started counting from nothing, and its commits were reported as none. A
// folder with no commit yet is still one with no head. Not parallel: the
// hook is the process's.
func TestGitThatDidNotAnswerIsAnErrorNotNothing(t *testing.T) {
	g, root := Git{}, t.TempDir()
	gittest.Run(t, root, "init", "-q", "-b", "main")
	if head, err := g.Head(ctx(t), root); err != nil || head != "" {
		t.Fatalf("a folder with no commit: head %q, error %v; want none and no error", head, err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, root, "add", "-A")
	gittest.Run(t, root, "commit", "-qm", "a")
	base, err := g.Head(ctx(t), root)
	if err != nil || base == "" {
		t.Fatalf("head %q, error %v", base, err)
	}

	restore := gitx.Intercept(func(_ context.Context, args []string) error {
		if slices.Contains(args, "rev-parse") || slices.Contains(args, "rev-list") {
			return context.DeadlineExceeded
		}
		return nil
	})
	t.Cleanup(restore)
	if head, err := g.Head(ctx(t), root); err == nil {
		t.Errorf("a head git did not give is %q and no error", head)
	}
	if made, err := g.Made(ctx(t), root, base); err == nil {
		t.Errorf("commits git did not list are %q and no error", made)
	}
}

func ctx(t *testing.T) context.Context { return t.Context() }
