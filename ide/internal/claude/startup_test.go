package claude

import (
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// waitFor polls until ok holds, or fails the test after a few seconds.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// startOnScreen starts a session whose terminal's output the test writes.
func startOnScreen(t *testing.T) (*fixture, proto.Session, chan<- []byte) {
	t.Helper()
	f := newFixture(t)
	terms := &screenTerms{}
	f.o.Terminals = terms
	s := f.start(t, proto.SessionStartParams{})
	return f, s, terms.started[0].out
}

// A launch whose screen shows one of Claude's questions before it starts,
// drawn as Claude draws it, is marked as waiting on a startup prompt. Once
// answered, its first hook moves it on as usual.
func TestALaunchShowingAStartupQuestionWaitsOnIt(t *testing.T) {
	for name, screen := range map[string]string{
		"folder trust": "\x1b[1mQuick\x1b[1Csafety\x1b[1Ccheck:\x1b[22m Is this a project you created or one you trust?\r\n\x1b[36m❯ 1. Yes, I trust this folder\x1b[39m",
		"bypass":       "WARNING: Claude Code running in Bypass Permissions mode\r\n  1. No, exit\r\n❯ 2. Yes, I accept",
		"MCP server":   "New MCP server found in .mcp.json: tools",
	} {
		t.Run(name, func(t *testing.T) {
			f, s, out := startOnScreen(t)
			out <- []byte(screen)
			waitFor(t, "the startup prompt", func() bool {
				got := f.get(t, s.ID)
				return got.State == proto.StateWaiting && got.WaitingFor == proto.WaitStartup
			})
			e, err := parse([]byte(`{"hook_event_name":"SessionStart","source":"startup"}`))
			if err != nil {
				t.Fatal(err)
			}
			f.Apply(s.ID, s.LaunchID, e)
			if got := f.get(t, s.ID); got.State != proto.StateIdle || got.WaitingFor != "" {
				t.Errorf("after SessionStart %s %q", got.State, got.WaitingFor)
			}
		})
	}
}

// A start that is only slow shows no question, and stays starting however
// long it takes; one that has started is not marked by a question on its
// screen later, in a reply say.
func TestASlowOrStartedLaunchIsNotMarked(t *testing.T) {
	f, s, out := startOnScreen(t)
	out <- []byte("╭───╮\r\n│ ✻ Welcome to Claude Code │\r\n")
	out <- []byte("  cwd: /work\r\n") // read only once the first chunk is done
	if got := f.get(t, s.ID); got.State != proto.StateStarting {
		t.Errorf("a slow start is %s %q", got.State, got.WaitingFor)
	}
	e, err := parse([]byte(`{"hook_event_name":"SessionStart","source":"startup"}`))
	if err != nil {
		t.Fatal(err)
	}
	f.Apply(s.ID, s.LaunchID, e)
	out <- []byte("To answer: pick Yes, I trust this folder")
	out <- []byte("\r\n")
	if got := f.get(t, s.ID); got.State != proto.StateIdle {
		t.Errorf("a started launch is %s %q", got.State, got.WaitingFor)
	}
}

// A question read from the screen of another launch, one a restart has
// replaced, does not mark this one.
func TestAScreenOfAnotherLaunchDoesNotMarkThisOne(t *testing.T) {
	f, s, _ := startOnScreen(t)
	f.mu.Lock()
	held := f.sessions[0]
	f.mu.Unlock()
	f.heldAtStartup(held, "an earlier launch")
	if got := f.get(t, s.ID); got.State != proto.StateStarting {
		t.Errorf("the launch is %s %q", got.State, got.WaitingFor)
	}
}
