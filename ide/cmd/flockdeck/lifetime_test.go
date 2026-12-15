package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Sessions that start, are watched in a window and end leave no goroutine
// running in the host: not the session's watchers, its terminal's or the
// window's readers.
func TestSessionsThatStartAndEndLeaveNothingRunning(t *testing.T) {
	if testing.Short() {
		t.Skip("starts 25 sessions")
	}
	buildOnPath(t, map[string]string{"./testdata/chattyclaude": "claude"})
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	freshState(t)
	c := serveHere(t).dial(t)
	at := c.open(t, idleRepo(t, git, filepath.Join(t.TempDir(), "repo"), 1, 1))
	session := func() {
		var s proto.Session
		c.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: at, Cols: 100, Rows: 30}, &s)
		c.call(t, "term.attach", proto.IDParams{ID: s.TermID}, nil)
		// Some output: the session's only stream is its terminal's.
		for had, end := c.data.Load(), time.Now().Add(30*time.Second); c.data.Load() == had; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no output came from the session's terminal")
			}
		}
		c.call(t, "sessions.end", proto.IDParams{ID: s.ID}, nil)
	}
	settled := func(before int) int {
		deadline := time.Now().Add(30 * time.Second)
		for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		return runtime.NumGoroutine()
	}
	// The first sessions start what the host keeps for later ones.
	for range 5 {
		session()
	}
	time.Sleep(3 * time.Second)
	before := runtime.NumGoroutine()
	for range 20 {
		session()
	}
	if n := settled(before); n > before {
		t.Errorf("%d goroutines after 20 sessions started and ended, %d before", n, before)
	}
}
