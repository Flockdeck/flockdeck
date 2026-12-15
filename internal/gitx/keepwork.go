package gitx

import (
	"bytes"
	"context"
)

// KeepWork writes everything the checkout at dir has that is not committed
// (staged, unstaged and untracked, though not ignored) into the repository
// as a commit on its HEAD, and gives the commit's id, or "" when there is
// nothing to keep. No branch, index or file of the checkout changes: the
// commit is found by its id alone, which a caller writes down before the
// checkout's work is thrown away. git keeps such a commit until it prunes
// unreachable objects, two weeks by default.
//
// It adds the working tree's files, which runs a clean filter, so a
// checkout whose configuration names a program is refused (see
// UnsafeReadConfig). The commit is Flockdeck's, so that it is made where no
// identity is set and runs no hook.
func KeepWork(ctx context.Context, dir, message string) (string, error) {
	if err := UnsafeReadConfig(ctx, dir); err != nil {
		return "", err
	}
	index, done, err := CopiedIndex(ctx, dir)
	if err != nil {
		return "", err
	}
	defer done()
	env := []string{
		"GIT_INDEX_FILE=" + index,
		"GIT_AUTHOR_NAME=Flockdeck", "GIT_AUTHOR_EMAIL=kept@flockdeck.invalid",
		"GIT_COMMITTER_NAME=Flockdeck", "GIT_COMMITTER_EMAIL=kept@flockdeck.invalid",
	}
	// Every file is read and hashed, which may take as long as a fetch.
	if _, err := runToEnv(ctx, networkTimeout, dir, env, nil, &bytes.Buffer{}, "add", "--all", "--", ":/"); err != nil {
		return "", err
	}
	tree, err := runEnvOut(ctx, dir, env, "write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"-c", "commit.gpgSign=false", "commit-tree", tree, "-m", message}
	// An unborn branch has no HEAD; the commit is then one of its own.
	if head, err := runEnvOut(ctx, dir, nil, "rev-parse", "--verify", "-q", "HEAD^{tree}"); err == nil && head != "" {
		if head == tree {
			return "", nil
		}
		parent, err := runEnvOut(ctx, dir, nil, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return "", err
		}
		args = append(args, "-p", parent)
	}
	return runEnvOut(ctx, dir, env, args...)
}
