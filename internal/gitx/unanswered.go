package gitx

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// Unanswered reports whether err is git giving no answer, as against an answer
// that is a refusal: a command given up on at its deadline or whose caller
// stopped waiting, one killed before it ended, or one shut out by a lock that
// another git held at that moment. What it was to read is then unknown, and a
// caller that reads it as "none" (no changes, no conflicts) tells the user
// something nobody found out.
func Unanswered(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ProcessState != nil && !exit.Exited() {
		// Ended by a signal: killed, not finished.
		return true
	}
	said := err.Error()
	if ce, ok := errors.AsType[*commandError](err); ok {
		said = ce.full
	}
	return transientIndexError(err) || strings.Contains(said, ".lock': File exists") || strings.Contains(said, "cannot lock ref")
}

// Intercept makes hook run before each git command, with the command's own
// context and arguments, until the returned func is called: an error hook
// returns is the command's failure, and git is not run. It is for the tests of
// other packages, to fail a command the way a loaded machine does; nothing else
// calls it.
func Intercept(hook func(ctx context.Context, args []string) error) (restore func()) {
	old := gitHook
	gitHook = hook
	return func() { gitHook = old }
}
