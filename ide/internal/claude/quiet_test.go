package claude

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A folder is quiet, for a refresh of its index, only while every session in
// it has ended its turn or ended: one starting, at work or waiting on an
// answer keeps it busy. A session elsewhere makes no difference.
func TestAFolderIsQuietOnlyWhileItsSessionsAreNotAtWork(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	if !f.QuietIn(f.root) {
		t.Fatal("a folder with no session is not quiet")
	}
	s := f.start(t, proto.SessionStartParams{Name: "one"})
	steps := []struct {
		event string
		want  proto.SessionState
		quiet bool
	}{
		{"", proto.StateStarting, false},
		{"UserPromptSubmit", proto.StateWorking, false},
		{"Stop", proto.StateFinished, true},
		{"UserPromptSubmit", proto.StateWorking, false},
	}
	for _, step := range steps {
		if step.event != "" {
			f.Apply(s.ID, s.LaunchID, Event{Name: step.event})
		}
		if got := f.get(t, s.ID).State; got != step.want {
			t.Fatalf("after %q the session is %s, want %s", step.event, got, step.want)
		}
		if got := f.QuietIn(f.root); got != step.quiet {
			t.Errorf("%s: quiet %v, want %v", step.want, got, step.quiet)
		}
		if !f.QuietIn(other) {
			t.Errorf("%s: a folder with no session in it is not quiet", step.want)
		}
	}
	f.terms.started[0].Close()
	f.waitState(t, s.ID, proto.StateExited)
	if !f.QuietIn(f.root) {
		t.Error("a folder whose only session exited is not quiet")
	}
}
