package gitx

import (
	"errors"
	"path/filepath"
	"strings"
)

// WriteIndex runs a git command that writes the index or the working tree,
// waiting out another git that holds the index lock, with input on its stdin.
// Only commit runs the repository's hooks (see configFor).
func WriteIndex(dir, input string, args ...string) error {
	return writingIndex(dir, input, nil, args...)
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
