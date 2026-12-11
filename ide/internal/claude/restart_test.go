package claude

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// reopen is the next host's manager on the same state, with terminals of its
// own.
func (f *fixture) reopen(t *testing.T) (*Manager, *fakeTerms) {
	t.Helper()
	o := f.o
	terms := &fakeTerms{}
	o.Terminals = terms
	m, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	m.version.exe, m.version.stamp, m.version.version = f.version.exe, f.version.stamp, f.version.version
	return m, terms
}

func (f *fixture) waitState(t *testing.T, id string, state proto.SessionState) {
	t.Helper()
	waitFor(t, "state "+string(state), func() bool { return f.get(t, id).State == state })
}

func startedIDs(terms *fakeTerms) []string {
	var ids []string
	for _, t := range terms.started {
		if i := slices.Index(t.spec.Argv, "--session-id"); i >= 0 {
			ids = append(ids, t.spec.Argv[i+1])
		}
	}
	return ids
}

// The sessions running when the host stops, for an update say, a finished
// helper waiting at its prompt among them, are started again by the next
// host. One whose process had ended on its own is not, and neither is one the
// user ended.
func TestRunningSessionsAreStartedAgainAfterTheHostRestarts(t *testing.T) {
	f := newFixture(t)
	lead := f.start(t, proto.SessionStartParams{Name: "lead"})
	helper, err := f.StartHelper(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Name: "helper"}, lead.ID)
	if err != nil {
		t.Fatal(err)
	}
	e, err := parse([]byte(`{"hook_event_name":"Stop","last_assistant_message":"done"}`))
	if err != nil {
		t.Fatal(err)
	}
	f.Apply(helper.ID, helper.LaunchID, e)
	quit := f.start(t, proto.SessionStartParams{Name: "quit"})
	f.terms.started[2].Close()
	f.waitState(t, quit.ID, proto.StateExited)
	ended := f.start(t, proto.SessionStartParams{Name: "ended"})
	if err := f.End(ended.ID); err != nil {
		t.Fatal(err)
	}

	f.Stop()
	for _, term := range f.terms.started[:2] {
		term.Close()
	}
	time.Sleep(100 * time.Millisecond)
	if got := f.get(t, helper.ID).State; got == proto.StateExited {
		t.Fatal("a process that ended with the host was marked exited")
	}

	again, terms := f.reopen(t)
	again.StartAgain(context.Background())
	if got := startedIDs(terms); !slices.Equal(got, []string{lead.ID, helper.ID}) {
		t.Fatalf("started %v again, want %v", got, []string{lead.ID, helper.ID})
	}
	for _, s := range again.List() {
		if s.ID == helper.ID && (s.ParentID != lead.ID || s.State != proto.StateStarting) {
			t.Errorf("the helper came back as %+v", s)
		}
	}

	// Once started again it is saved as running, and a host that stops now
	// starts it once more; nothing is started twice.
	again.StartAgain(context.Background())
	if len(terms.started) != 2 {
		t.Errorf("a second StartAgain started %d", len(terms.started)-2)
	}
	again.Stop()
	third, terms3 := f.reopen(t)
	third.StartAgain(context.Background())
	if got := startedIDs(terms3); !slices.Equal(got, []string{lead.ID, helper.ID}) {
		t.Errorf("the third host started %v", got)
	}
}

// A session the user starts by hand before the host gets to it is not
// started a second time.
func TestASessionStartedByHandIsLeftRunning(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	f.Stop()
	again, terms := f.reopen(t)
	if _, err := again.Restart(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	again.StartAgain(context.Background())
	if len(terms.started) != 1 {
		t.Errorf("started %d processes", len(terms.started))
	}
}
