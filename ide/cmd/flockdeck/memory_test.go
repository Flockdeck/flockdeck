package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/procstat"
)

// TestHostMemory measures what the host holds with a busy state: 20 projects,
// 5 of them folders of 4 repositories, all opened as a window opens them, a
// history of 50,000 changes, 30 sessions and 10 shells writing output fast
// enough to fill their scrollback, and then a window attached to each. It is
// a measurement, not a check, so it runs only when HOST_MEMORY is set;
// HOST_LOAD_PROFILE names a folder for the heap profiles.
func TestHostMemory(t *testing.T) {
	if os.Getenv("HOST_MEMORY") == "" {
		t.Skip("set HOST_MEMORY to measure what the host holds")
	}
	buildOnPath(t, map[string]string{"./testdata/chattyclaude": "claude"})
	t.Setenv("CHATTY_EVERY", "1ms")
	(startupState{projects: 20, multi: 5, history: 50000}).seed(t)
	h := serveHere(t)
	c := h.dial(t)
	t.Logf("started: %s", withHost(snapshot()))

	var list proto.ProjectList
	c.call(t, "projects.list", proto.Empty{}, &list)
	for _, p := range list.Projects {
		c.firstScreen(t, p, nil)
		c.call(t, "history.folder", proto.PathParams{CheckoutParams: proto.CheckoutParams{ProjectID: p.ID}}, nil)
	}
	time.Sleep(10 * time.Second) // the watchers' first walks
	t.Logf("%d projects open: %s", len(list.Projects), withHost(snapshot()))
	profile(t, "memory projects")

	var terms, sessions []string
	for i := range 30 {
		var s proto.Session
		at := proto.CheckoutParams{ProjectID: list.Projects[i%len(list.Projects)].ID}
		c.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: at, Cols: 120, Rows: 40}, &s)
		terms, sessions = append(terms, s.TermID), append(sessions, s.ID)
	}
	for i := range 10 {
		var term proto.Terminal
		at := proto.CheckoutParams{ProjectID: list.Projects[i%len(list.Projects)].ID}
		c.call(t, "term.open", proto.TermOpenParams{CheckoutParams: at, Cols: 120, Rows: 40}, &term)
		c.call(t, "term.input", proto.TermInputParams{ID: term.ID, Data: "claude\r"}, nil)
		terms = append(terms, term.ID)
	}
	time.Sleep(30 * time.Second)
	t.Logf("30 sessions and 10 shells writing, no window attached: %s", withHost(snapshot()))
	profile(t, "memory terminals")

	for _, id := range terms {
		c.call(t, "term.attach", proto.IDParams{ID: id}, nil)
	}
	for i := range 6 {
		time.Sleep(10 * time.Second)
		t.Logf("all 40 attached, after %ds: %s", 10*(i+1), withHost(snapshot()))
	}
	profile(t, "memory attached")

	for _, id := range sessions {
		c.call(t, "sessions.end", proto.IDParams{ID: id}, nil)
	}
	for _, id := range terms[30:] {
		c.call(t, "term.close", proto.IDParams{ID: id}, nil)
	}
	time.Sleep(10 * time.Second)
	t.Logf("all ended: %s", withHost(snapshot()))
	profile(t, "memory ended")
}

// withHost adds the memory of this process alone, without the terminals'.
func withHost(s hostState) string {
	m, _ := procstat.Read(os.Getpid())
	return fmt.Sprintf("%s, this process %d MB", s, m.RSS>>20)
}
