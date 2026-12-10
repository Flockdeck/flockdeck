package history

import (
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

const (
	// shellGrace is how long after a session's shell command ends a change
	// is still taken to be its: a program it started may write as it exits.
	shellGrace = 2 * time.Second
	// shellLongest is how long a shell command is taken to run when its end is
	// never reported, as when its session was stopped.
	shellLongest = 10 * time.Minute
	// shellKept is how long a command is remembered after its window closes.
	// A sweep can find a change well after it was made.
	shellKept = 10 * time.Minute
	// maxShellRuns is the most commands remembered in one checkout; the
	// oldest go first.
	maxShellRuns = 256
)

// shellRun is one shell command a session ran in a checkout. End is zero
// while it runs.
type shellRun struct {
	session, id string
	by          proto.HistoryAuthor
	start, end  time.Time
}

// until is the end of the time in which a change is the command's.
func (r shellRun) until() time.Time {
	if r.end.IsZero() {
		return r.start.Add(shellLongest)
	}
	return r.end.Add(shellGrace)
}

// shellWriter is who wrote a change made at at, from the shell commands run
// in its checkout: the session whose command was running then or had just
// ended, or nobody when no session's was, or when more than one session's
// was, since either could have made it.
func shellWriter(runs []shellRun, at time.Time) proto.HistoryAuthor {
	if r, ok := shellRunAt(runs, at); ok {
		return r.by
	}
	return proto.HistoryAuthor{}
}

// shellRunAt is the command whose session wrote a change made at at, by
// shellWriter's rule, and false when there is no one session.
func shellRunAt(runs []shellRun, at time.Time) (shellRun, bool) {
	var writer *shellRun
	for i, r := range runs {
		if at.Before(r.start) || at.After(r.until()) {
			continue
		}
		if writer != nil && writer.session != r.session {
			return shellRun{}, false
		}
		writer = &runs[i]
	}
	if writer == nil {
		return shellRun{}, false
	}
	return *writer, true
}

// ShellStarted marks a session's shell command running in dir. id tells it
// from another command of the session running at once.
func (b *Book) ShellStarted(dir, session, id string, by proto.HistoryAuthor) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.o.Now()
	b.nudgeLocked(dir)
	runs := append(slices.DeleteFunc(b.shells[dir], func(r shellRun) bool {
		return now.After(r.until().Add(shellKept))
	}), shellRun{session: session, id: id, by: by, start: now})
	if over := len(runs) - maxShellRuns; over > 0 {
		runs = slices.Delete(runs, 0, over)
	}
	b.shells[dir] = runs
}

// ShellEnded marks the end of a command ShellStarted marked. An empty id ends
// every command of the session still running in dir.
func (b *Book) ShellEnded(dir, session, id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	runs := b.shells[dir]
	for i := range runs {
		if r := &runs[i]; r.session == session && (id == "" || r.id == id) && r.end.IsZero() {
			r.end = b.o.Now()
			if id != "" {
				return
			}
		}
	}
}
