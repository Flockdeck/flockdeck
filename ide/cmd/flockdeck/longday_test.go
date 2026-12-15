package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/coder/websocket"
	"github.com/jmwri/flockdeck/ide/internal/procstat"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A working day, in minutes: ten sessions write output the whole time while
// twenty windows stay open, one of them replaced each cycle. The new window
// reads what a window reads at first, attaches to every session, types into
// one, saves a file and asks for the git status. Where TestSoak starts and
// ends what it uses, this keeps the sessions and their scrollback for the
// whole day, so it finds what grows with the output written or with the
// windows that came and went. procstat.Soak samples it, with SOAK_CYCLES.
func TestLongDay(t *testing.T) {
	var state string
	soak := procstat.StartSoak(t,
		procstat.Column{Name: "files", Value: func() int64 { n, _ := folderSize(state); return int64(n) }},
		procstat.Column{Name: "stateKB", Value: func() int64 { _, size := folderSize(state); return size >> 10 }},
	)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	freshState(t)
	if state, err = os.UserConfigDir(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHATTY_EVERY", "20ms")
	buildOnPath(t, map[string]string{"./testdata/chattyclaude": "claude"})
	h := serveHere(t)
	dir := idleRepo(t, git, filepath.Join(t.TempDir(), "day"), 3, 5)

	first := h.dialUntilClosed(t)
	open := first.open(t, dir)
	project := proto.Project{ID: open.ProjectID}
	var terms []string
	for range 10 {
		var s proto.Session
		first.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: open, Cols: 120, Rows: 40}, &s)
		terms = append(terms, s.TermID)
	}
	windows := []*testClient{first}
	for range 19 {
		windows = append(windows, h.dialUntilClosed(t))
	}
	defer func() {
		for _, c := range windows {
			c.close()
		}
	}()

	for i := range soak.Cycles + 1 {
		soak.Sample(i)
		if i == soak.Cycles {
			break
		}
		windows[i%len(windows)].close()
		c := h.dialUntilClosed(t)
		windows[i%len(windows)] = c
		c.firstScreen(t, project, nil)
		for _, id := range terms {
			c.call(t, "term.attach", proto.IDParams{ID: id}, nil)
		}
		c.call(t, "term.input", proto.TermInputParams{ID: terms[i%len(terms)], Data: fmt.Sprintf("line %d\r", i)}, nil)
		c.save(t, proto.PathParams{CheckoutParams: open, Path: fmt.Sprintf("notes%d.txt", i%5)}, fmt.Sprintf("cycle %d\n", i))
		c.call(t, "vcs.status", open, &proto.StatusResult{})
	}
}

// save writes text to the file at path, as the editor's Save does. It keeps
// what streams send only while it waits for its own: the window's terminals
// would otherwise be kept too, in this process, and counted as the host's.
func (c *testClient) save(t *testing.T, path proto.PathParams, text string) {
	t.Helper()
	c.keepStreams()
	defer func() {
		c.mu.Lock()
		c.streams = nil
		c.mu.Unlock()
	}()
	var w proto.StreamResult
	c.call(t, "files.write", proto.WriteParams{PathParams: path, Size: int64(len(text))}, &w)
	for _, f := range []proto.Frame{{Type: proto.FrameData, Stream: w.Stream, Payload: []byte(text)}, {Type: proto.FrameClose, Stream: w.Stream}} {
		b, _ := f.Encode()
		if err := c.ws.Write(c.ctx, websocket.MessageBinary, b); err != nil {
			t.Fatal(err)
		}
	}
	c.stream(t, w.Stream)
}
