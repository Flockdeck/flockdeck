package gitx

import "errors"

// WriteIndex runs a git command that writes the index or the working tree,
// waiting out another git that holds the index lock, with input on its stdin.
// Only commit runs the repository's hooks (see configFor).
func WriteIndex(dir, input string, args ...string) error { return writingIndex(dir, input, args...) }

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
