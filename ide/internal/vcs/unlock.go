package vcs

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// stale is gitx.StaleLock, which a test replaces: whether a git runs is the
// computer's, and other tests run git meanwhile.
var stale = gitx.StaleLock

// lockArgs asks git where the index's lock is, after operationArgs.
var lockArgs = []string{"--git-path", "index.lock"}

// lockFrom is the index lock's path from git's answers to operationArgs and
// lockArgs, or "" when it was not asked.
func lockFrom(dir string, answers []string) string {
	at := len(operationMarks) + 1
	if len(answers) <= at {
		return ""
	}
	p := strings.TrimSpace(answers[at])
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p
}

// Unlock removes the index.lock of dir's repository that a git which stopped
// part way left, so that git can go on. A lock that may be a running git's,
// being new or with a git running, is refused and left.
func Unlock(ctx context.Context, dir string) error {
	_, answers, err := repoAsking(ctx, dir, append(operationArgs(), lockArgs...)...)
	if err != nil {
		return err
	}
	lock := lockFrom(dir, answers)
	if lock == "" {
		return coded(proto.CodeNotFound, "git did not say where the repository's lock is")
	}
	judged, err := os.Lstat(lock)
	if os.IsNotExist(err) {
		return nil
	}
	inUse := coded(proto.CodeConflict, "a git command may be using the repository; wait for it to finish, then try again")
	if !stale(lock) {
		return inUse
	}
	// Only the lock judged stale is removed. Between the check and here its
	// git may have ended and another started, which made a lock of its own:
	// removing that one would let two gits write the index at once.
	now, err := os.Lstat(lock)
	switch {
	case os.IsNotExist(err):
		return nil
	case err != nil || judged == nil || !os.SameFile(judged, now) || !now.ModTime().Equal(judged.ModTime()):
		return inUse
	}
	if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
