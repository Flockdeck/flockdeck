package history

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestShellWriter(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	figs := proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Figs"}
	plums := proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Plums"}
	nobody := proto.HistoryAuthor{}
	ran := func(session string, by proto.HistoryAuthor, start, end int) shellRun {
		r := shellRun{session: session, by: by, start: at(start)}
		if end >= 0 {
			r.end = at(end)
		}
		return r
	}
	for _, c := range []struct {
		name string
		runs []shellRun
		at   time.Time
		want proto.HistoryAuthor
	}{
		{"no command", nil, at(5), nobody},
		{"during a command", []shellRun{ran("a", figs, 0, 10)}, at(5), figs},
		{"as it starts", []shellRun{ran("a", figs, 0, 10)}, at(0), figs},
		{"before it starts", []shellRun{ran("a", figs, 0, 10)}, at(-1), nobody},
		{"within the grace after it ends", []shellRun{ran("a", figs, 0, 10)}, at(10).Add(shellGrace), figs},
		{"past the grace", []shellRun{ran("a", figs, 0, 10)}, at(10).Add(shellGrace + time.Millisecond), nobody},
		{"still running", []shellRun{ran("a", figs, 0, -1)}, at(300), figs},
		{"running past the longest a command is taken to run", []shellRun{ran("a", figs, 0, -1)}, t0.Add(shellLongest + time.Second), nobody},
		{"two commands of one session", []shellRun{ran("a", figs, 0, 10), ran("a", figs, 5, 20)}, at(7), figs},
		{"two sessions at once", []shellRun{ran("a", figs, 0, 10), ran("b", plums, 5, 20)}, at(7), nobody},
		{"two sessions, one of them over", []shellRun{ran("a", figs, 0, 3), ran("b", plums, 5, 20)}, at(7), plums},
		{"two sessions with one name are two", []shellRun{ran("a", figs, 0, 10), ran("b", figs, 0, 10)}, at(5), nobody},
	} {
		if got := shellWriter(c.runs, c.at); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A change found after a session's shell command, by the watcher or a sweep,
// is credited by when the file was written; one written while two sessions'
// commands ran is credited to neither.
func TestChangesAreCreditedToTheShellCommandRunningThen(t *testing.T) {
	f := newFixture(t)
	figs := proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Figs"}
	plums := proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Plums"}
	start := f.now
	f.ShellStarted(dir, "s1", "call-1", figs)
	f.now = f.now.Add(5 * time.Second)
	f.ShellEnded(dir, "s1", "call-1")
	f.ShellStarted(dir, "s1", "call-2", figs)
	f.ShellStarted(dir, "s2", "call-3", plums)
	f.now = f.now.Add(5 * time.Second)
	f.ShellEnded(dir, "s1", "")
	f.ShellEnded(dir, "s2", "call-3")
	f.now = f.now.Add(time.Minute) // found later, as by a sweep

	for rel, written := range map[string]time.Time{
		"alone.go":  start.Add(3 * time.Second),
		"both.go":   start.Add(7 * time.Second),
		"after.go":  start.Add(30 * time.Second),
		"before.go": start.Add(-time.Second),
	} {
		f.src.Put(dir, rel, []byte(rel))
		f.src.Touch(dir, rel, written)
	}
	f.Changed(dir, []string{"alone.go", "both.go", "after.go", "before.go"})
	for rel, want := range map[string]proto.HistoryAuthor{"alone.go": figs, "both.go": {}, "after.go": {}, "before.go": {}} {
		if v := f.File(dir, rel); len(v) != 1 || v[0].By != want {
			t.Errorf("%s: %+v, want %+v", rel, v, want)
		}
	}
}

// A checkout remembers a bounded number of shell commands, newest kept, and
// forgets them once it is no longer open: each hook call adds one.
func TestShellCommandsAreBounded(t *testing.T) {
	f := newFixture(t)
	figs := proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Figs"}
	for i := range maxShellRuns + 50 {
		f.ShellStarted(dir, "s1", fmt.Sprint("call-", i), figs)
	}
	f.mu.Lock()
	runs := slices.Clone(f.shells[dir])
	f.mu.Unlock()
	if len(runs) != maxShellRuns || runs[len(runs)-1].id != fmt.Sprint("call-", maxShellRuns+49) {
		t.Fatalf("%d runs kept, the last %q", len(runs), runs[len(runs)-1].id)
	}
	f.sweepDue(context.Background(), nil)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.shells) != 0 {
		t.Errorf("a closed checkout's commands are kept: %d", len(f.shells[dir]))
	}
}
