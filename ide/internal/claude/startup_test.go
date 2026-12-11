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

// A launch that sends no hook, as one held at a question in its pane before
// SessionStart, is marked as waiting on a startup prompt. Once answered, its
// first hook moves it on as usual.
func TestALaunchHeldBeforeItsFirstHookWaitsOnAStartupPrompt(t *testing.T) {
	f := newFixture(t)
	f.startup = 50 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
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
}

// A launch that has started by then is left alone.
func TestAStartedLaunchIsNotMarked(t *testing.T) {
	f := newFixture(t)
	f.startup = 50 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	e, err := parse([]byte(`{"hook_event_name":"SessionStart","source":"startup"}`))
	if err != nil {
		t.Fatal(err)
	}
	f.Apply(s.ID, s.LaunchID, e)
	time.Sleep(200 * time.Millisecond)
	if got := f.get(t, s.ID); got.State != proto.StateIdle {
		t.Errorf("a started launch is %s %q", got.State, got.WaitingFor)
	}
}
