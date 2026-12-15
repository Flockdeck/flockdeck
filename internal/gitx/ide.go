package gitx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// WriteIndex runs a git command that writes the index or the working tree,
// waiting out another git that holds the index lock, with input on its stdin.
// Only commit runs the repository's hooks (see configFor).
func WriteIndex(dir, input string, args ...string) error {
	return writingIndex(dir, input, nil, args...)
}

// WriteIndexIn is WriteIndex on index, a file of the caller's, in place of
// the checkout's own index, which it leaves as it is.
func WriteIndexIn(dir, index, input string, args ...string) error {
	return writingIndex(dir, input, []string{"GIT_INDEX_FILE=" + index}, args...)
}

// CopiedIndex copies the checkout's index into a new folder of its own, for
// WriteIndexIn, without taking the index's lock. done removes the copy.
func CopiedIndex(ctx context.Context, dir string) (index string, done func(), err error) {
	out, _, err := runCapture(ctx, commandTimeout, dir, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", nil, err
	}
	real := strings.TrimSpace(out)
	if !filepath.IsAbs(real) {
		real = filepath.Join(dir, real)
	}
	// git writes index.lock beside the copy, so the copy has a folder of its own.
	folder, err := os.MkdirTemp("", "flockdeck-index-")
	if err != nil {
		return "", nil, err
	}
	done = func() { _ = os.RemoveAll(folder) }
	index = filepath.Join(folder, "index")
	if err := copyIndexRetrying(real, index); err != nil {
		done()
		return "", nil, err
	}
	return index, done, nil
}

// RefreshIndex runs git update-index --refresh once, writing into the index
// the stat data of files whose content has not changed, so that a status
// need not read them again. Another git holding the index lock makes it fail
// at once: it never waits, as WriteIndex does. It reads the content of
// files whose stat data changed, which runs a clean filter, so a repository
// whose own configuration names a program is not refreshed (see
// UnsafeReadConfig).
func RefreshIndex(ctx context.Context, dir string) error {
	if err := UnsafeReadConfig(ctx, dir); err != nil {
		return err
	}
	_, err := runUntil(ctx, dir, "update-index", "-q", "--refresh")
	return err
}

// WriteIndexWithTodo is WriteIndex for git rebase --interactive: the todo list
// git would open in an editor is replaced by a copy of the file todo, which
// the caller wrote. todo is the caller's own path, never text from a user,
// since git hands the editor setting to a shell; a path holding a quote is
// refused.
func WriteIndexWithTodo(dir, todo string, args ...string) error {
	if strings.ContainsAny(todo, "'\n") {
		return &gitError{"the rebase's todo list is in a folder whose name git cannot be given"}
	}
	return writingIndex(dir, "", []string{"GIT_SEQUENCE_EDITOR=cp '" + filepath.ToSlash(todo) + "'"}, args...)
}

// ErrorOutput is everything git wrote about a command that failed, where err's
// own message holds only the first lines; for any other error it is the
// message.
func ErrorOutput(err error) string {
	var c *commandError
	if errors.As(err, &c) {
		return c.full
	}
	if err == nil {
		return ""
	}
	return err.Error()
}
