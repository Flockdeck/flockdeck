package gittest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Runs is the git commands f starts, from git's own trace: each command git
// runs as itself names its arguments there once. It sets GIT_TRACE for f, so
// its test cannot run in parallel.
func Runs(t *testing.T, f func()) []string {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	f()
	t.Setenv("GIT_TRACE", "")
	b, err := os.ReadFile(trace)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var runs []string
	for line := range strings.SplitSeq(string(b), "\n") {
		if _, cmd, ok := strings.Cut(line, "trace: built-in: "); ok {
			runs = append(runs, cmd)
		}
	}
	return runs
}

// Span is one git command f started, and when it ran.
type Span struct {
	Args       []string // after "git" and any -c settings
	Start, End time.Time
}

// Spans is the git commands f starts, from git's event trace, in the order
// they started. Like Runs it sets the environment, so its test cannot run in
// parallel.
func Spans(t *testing.T, f func()) []Span {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "events")
	t.Setenv("GIT_TRACE2_EVENT", trace)
	f()
	t.Setenv("GIT_TRACE2_EVENT", "")
	b, err := os.ReadFile(trace)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var spans []Span
	at := map[string]int{}
	lines := bufio.NewScanner(bytes.NewReader(b))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var e struct {
			Event, SID string
			Time       time.Time
			Argv       []string
		}
		// A command git starts for itself has a session id under its own.
		if json.Unmarshal(lines.Bytes(), &e) != nil || strings.Contains(e.SID, "/") {
			continue
		}
		switch e.Event {
		case "start":
			args := e.Argv[min(1, len(e.Argv)):]
			for len(args) > 1 && args[0] == "-c" {
				args = args[2:]
			}
			at[e.SID] = len(spans)
			spans = append(spans, Span{Args: args, Start: e.Time})
		case "exit":
			if i, ok := at[e.SID]; ok {
				spans[i].End = e.Time
			}
		}
	}
	return spans
}
