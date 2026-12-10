package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// staleRepo is a checkout of n files, one of them (README.md) changed, whose files
// can be given stale stat data again with the returned function: what git diff and
// update-index rewrite the index for.
func staleRepo(t *testing.T, n int) (repo string, makeStale func(round int)) {
	t.Helper()
	repo = newRepo(t)
	for i := 0; i < n; i++ {
		write(t, repo, fmt.Sprintf("f%03d.txt", i), fmt.Sprintf("file %d\nbody\n", i))
	}
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "many")
	write(t, repo, "README.md", "changed\n")
	return repo, func(round int) {
		when := time.Now().Add(time.Duration(round+1) * time.Hour)
		for i := 0; i < n; i += 3 {
			_ = os.Chtimes(filepath.Join(repo, fmt.Sprintf("f%03d.txt", i)), when, when)
		}
	}
}

// A command refused the index because something was replacing it asks again; any
// other failure is not asked about again, and the number of asks is bounded.
func TestRetryIndexAsksAgainOnlyForARefusedIndex(t *testing.T) {
	oldWait, oldN := indexRetryWait, indexRetries
	indexRetryWait, indexRetries = time.Millisecond, 3
	t.Cleanup(func() { indexRetryWait, indexRetries = oldWait, oldN })

	calls := 0
	err := retryIndex(func() error {
		calls++
		if calls < 3 {
			return errors.New("git status: .git/index: index file open failed: Permission denied")
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Errorf("a refused index: %d calls, %v, want 3 calls and success", calls, err)
	}
	calls = 0
	err = retryIndex(func() error { calls++; return errors.New("git status: not a git repository") })
	if err == nil || calls != 1 {
		t.Errorf("another failure: %d calls, %v, want one call and the error", calls, err)
	}
	calls = 0
	err = retryIndex(func() error {
		calls++
		return errors.New("index file open failed: Permission denied")
	})
	if err == nil || calls != 4 {
		t.Errorf("an index that stays refused: %d calls, %v, want the first and three more", calls, err)
	}
	for msg, want := range map[string]bool{
		"fatal: .git/index: index file open failed: Permission denied": true,
		"error: C:/repo/.git/index: Permission denied":                 true,
		"index file open failed: Permission denied":                    true,
		// A path with "index" in it is not the index.
		"error: open(\"src/index.js\"): Permission denied":                   false,
		"fatal: unable to read C:/work/index-notes/a.txt: Permission denied": false,
		"fatal: Unable to create '.git/index.lock': Permission denied":       false,
		"fatal: cannot open C:/Users/me/index/pack: Permission denied":       false,
		"warning: could not index the repository: Operation not permitted":   false,
		"fatal: unable to access 'index.html': Permission denied":            false,
		"fatal: bad object index: No such file":                              false,
	} {
		if got := transientIndexError(errors.New(msg)); got != want {
			t.Errorf("transientIndexError(%q) = %v, want %v", msg, got, want)
		}
	}
}

// withHook sets gitHook for the test, and puts it back.
func withHook(t *testing.T, hook func(ctx context.Context, args []string) error) {
	t.Helper()
	old := gitHook
	gitHook = hook
	t.Cleanup(func() { gitHook = old })
}
