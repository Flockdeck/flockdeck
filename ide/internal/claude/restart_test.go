package claude

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/proto"
)

// reopen is the next host's manager on the same state, with terminals of its
// own. It waits for no session to start unless a test says so.
func (f *fixture) reopen(t *testing.T) (*Manager, *fakeTerms) {
	t.Helper()
	f.written()
	o := f.o
	terms := &fakeTerms{}
	o.Terminals = terms
	m, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	m.version.exe, m.version.stamp, m.version.version = f.version.exe, f.version.stamp, f.version.version
	m.again = time.Millisecond
	t.Cleanup(m.flush)
	f.hosts = append(f.hosts, m)
	return m, terms
}

func (f *fixture) waitState(t *testing.T, id string, state proto.SessionState) {
	t.Helper()
	waitFor(t, "state "+string(state), func() bool { return f.get(t, id).State == state })
}

// sessionOf is a session of m.
func sessionOf(t *testing.T, m *Manager, id string) proto.Session {
	t.Helper()
	for _, s := range m.List() {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no session %s", id)
	return proto.Session{}
}

// started sends m the first hook of a session's launch.
func started(t *testing.T, m *Manager, id string) {
	t.Helper()
	e, err := parse([]byte(`{"hook_event_name":"SessionStart","source":"resume"}`))
	if err != nil {
		t.Fatal(err)
	}
	m.Apply(id, sessionOf(t, m, id).LaunchID, e)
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

// The sessions running when the host stops, a finished helper waiting at its
// prompt among them, are started again by the next host. One whose process had
// ended on its own is not, and neither is one the user ended.
func TestRunningSessionsAreStartedAgainAfterTheHostRestarts(t *testing.T) {
	f := newFixture(t)
	at := time.Now()
	f.clock = func() time.Time { return at }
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

	f.clock = func() time.Time { return at.Add(time.Hour) }
	f.Stop()
	for _, term := range f.terms.started[:2] {
		term.Close()
	}
	time.Sleep(100 * time.Millisecond)
	if got := f.get(t, helper.ID).State; got == proto.StateExited {
		t.Fatal("a process that ended with the host was marked exited")
	}

	again, terms := f.reopen(t)
	// Until they start, those to start again say so, and the others do not.
	for _, s := range again.List() {
		if want := s.ID == lead.ID || s.ID == helper.ID; s.Resuming != want {
			t.Errorf("%s reads as about to start again: %v", s.Name, s.Resuming)
		}
	}
	again.StartAgain(context.Background())
	if got := startedIDs(terms); !slices.Equal(got, []string{lead.ID, helper.ID}) {
		t.Fatalf("started %v again, want %v", got, []string{lead.ID, helper.ID})
	}
	for _, s := range again.List() {
		if s.Resuming {
			t.Errorf("%s still reads as about to start again once started", s.Name)
		}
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

// runAgain starts StartAgain on m in the background, and returns a wait for
// it to finish, which fails the test if it is still waiting on a session.
func runAgain(m *Manager) func(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.StartAgain(context.Background())
	}()
	return func(t *testing.T) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("StartAgain is still waiting for a session to start")
		}
	}
}

// Sessions are started again one at a time: the next once the last has sent
// its first hook, so that many do not take memory at once.
func TestStartAgainWaitsForEachSessionToStart(t *testing.T) {
	f := newFixture(t)
	a, b := f.start(t, proto.SessionStartParams{Name: "a"}), f.start(t, proto.SessionStartParams{Name: "b"})
	f.Stop()
	again, _ := f.reopen(t)
	again.again = time.Hour
	finish := runAgain(again)
	waitFor(t, "a to start", func() bool { return sessionOf(t, again, a.ID).State == proto.StateStarting })
	if got := sessionOf(t, again, b.ID).State; got != proto.StateUnknown {
		t.Fatalf("b is %s before a has started", got)
	}
	started(t, again, a.ID)
	waitFor(t, "b to start", func() bool { return sessionOf(t, again, b.ID).State == proto.StateStarting })
	started(t, again, b.ID)
	finish(t)
}

// A session the user starts by hand while the host is still starting others
// is not started a second time.
func TestASessionStartedByHandMeanwhileIsLeftRunning(t *testing.T) {
	f := newFixture(t)
	a, b := f.start(t, proto.SessionStartParams{Name: "a"}), f.start(t, proto.SessionStartParams{Name: "b"})
	f.Stop()
	again, terms := f.reopen(t)
	again.again = time.Hour
	finish := runAgain(again)
	waitFor(t, "a to start", func() bool { return sessionOf(t, again, a.ID).State == proto.StateStarting })
	if _, err := again.Restart(context.Background(), b.ID); err != nil {
		t.Fatal(err)
	}
	started(t, again, a.ID)
	finish(t)
	n := 0
	for _, id := range startedIDs(terms) {
		if id == b.ID {
			n++
		}
	}
	if n != 1 {
		t.Errorf("b was started %d times", n)
	}
}

// A session comes back in the permission mode it was last in, which the user
// may have changed since it started.
func TestASessionIsStartedAgainInTheModeItWasLastIn(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{PermissionMode: "bypassPermissions"})
	e, err := parse([]byte(`{"hook_event_name":"UserPromptSubmit","permission_mode":"default"}`))
	if err != nil {
		t.Fatal(err)
	}
	f.Apply(s.ID, s.LaunchID, e)
	f.Stop()
	again, terms := f.reopen(t)
	again.StartAgain(context.Background())
	if len(terms.started) != 1 {
		t.Fatalf("started %d", len(terms.started))
	}
	argv := terms.started[0].spec.Argv
	if i := slices.Index(argv, "--permission-mode"); i < 0 || argv[i+1] != "default" {
		t.Errorf("started again with %q", argv)
	}
}

// projectRoots are open projects, each with its own folder.
type projectRoots map[string]string

func (p projectRoots) Get(id string) (proto.Project, error) {
	root, ok := p[id]
	if !ok {
		return proto.Project{}, api.Errorf(proto.CodeNotFound, "that project is not open")
	}
	return proto.Project{ID: id, Root: root}, nil
}

func (p projectRoots) Checkout(c proto.CheckoutParams) (string, error) {
	_, err := p.Get(c.ProjectID)
	return p[c.ProjectID], err
}

// A session whose project was closed, whose folder is gone, or that fails to
// start is not started again, then or by any later host.
func TestASessionThatCannotRunIsNotStartedAgain(t *testing.T) {
	f := newFixture(t)
	projects := projectRoots{"open": t.TempDir(), "closed": t.TempDir(), "gone": t.TempDir(), "fails": t.TempDir()}
	f.o.Projects = projects
	ids := map[string]string{}
	for project := range projects {
		s, err := f.Start(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: project}})
		if err != nil {
			t.Fatal(err)
		}
		ids[project] = s.ID
	}
	f.Stop()
	if err := os.RemoveAll(projects["gone"]); err != nil {
		t.Fatal(err)
	}
	delete(projects, "closed")
	again, terms := f.reopen(t)
	again.o.Terminals = failingFor{terms, filepath.Clean(projects["fails"])}
	again.StartAgain(context.Background())
	if got := startedIDs(terms); !slices.Equal(got, []string{ids["open"]}) {
		t.Fatalf("started %v, want only the open one", got)
	}
	// Each says why, on the session the user sees.
	for project, want := range map[string]string{
		"open":   "",
		"closed": "Flockdeck did not start this session again: its project is closed.",
		"gone":   "Flockdeck did not start this session again: its folder is gone.",
		"fails":  "Flockdeck did not start this session again: Claude could not be started.",
	} {
		if got := sessionOf(t, again, ids[project]).Notice; got != want {
			t.Errorf("the %s session says %q, want %q", project, got, want)
		}
	}
	third, terms3 := f.reopen(t)
	third.StartAgain(context.Background())
	if got := startedIDs(terms3); !slices.Equal(got, []string{ids["open"]}) {
		t.Errorf("the third host started %v", got)
	}
}

// failingFor refuses to start a terminal in one folder, as a missing claude
// or a full machine would.
type failingFor struct {
	*fakeTerms
	dir string
}

func (f failingFor) Start(s term.Spec) (Terminal, error) {
	if filepath.Clean(s.Dir) == f.dir {
		return nil, os.ErrPermission
	}
	return f.fakeTerms.Start(s)
}

// A session that was started again and then ended on its own stays stopped
// when the host restarts after that.
func TestASessionThatEndsAfterStartingAgainStaysStopped(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	f.Stop()
	again, terms := f.reopen(t)
	again.StartAgain(context.Background())
	terms.started[0].Close()
	waitFor(t, "the exit", func() bool { return sessionOf(t, again, s.ID).State == proto.StateExited })
	third, terms3 := f.reopen(t)
	third.StartAgain(context.Background())
	if len(terms3.started) != 0 {
		t.Errorf("started %v again", startedIDs(terms3))
	}
}

// When its project is forgotten for good, a session with no process is taken
// off the list, and one still running is not started again after a restart.
func TestAForgottenProjectsSessionsGo(t *testing.T) {
	f := newFixture(t)
	running, exited := f.start(t, proto.SessionStartParams{Name: "running"}), f.start(t, proto.SessionStartParams{Name: "exited"})
	f.terms.started[1].Close()
	f.waitState(t, exited.ID, proto.StateExited)
	f.ForgetProject("p")
	if got := f.List(); len(got) != 1 || got[0].ID != running.ID {
		t.Fatalf("sessions %+v", got)
	}
	f.Stop()
	again, terms := f.reopen(t)
	again.StartAgain(context.Background())
	if len(terms.started) != 0 {
		t.Errorf("started %v again", startedIDs(terms))
	}
}

// However the host stops, the sessions running then come back with the next
// host: after a quit, a signal or an update's restart (Stop, then the
// processes end with the host), after a sign-out or shutdown (the processes
// end a moment before the host hears of it), and after a crash (no Stop). This
// holds for a session an earlier start resumed. A session whose process ended
// on its own well before the stop stays stopped.
func TestTheSessionsRunningWhenTheHostStopsComeBack(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func(t *testing.T, m *Manager, terms *fakeTerms, id string)
	}{
		{"quit, signal or restart", func(_ *testing.T, m *Manager, terms *fakeTerms, _ string) {
			m.Stop()
			terms.started[0].Close()
		}},
		{"sign-out or shutdown", func(t *testing.T, m *Manager, terms *fakeTerms, id string) {
			at := time.Now()
			m.clock = func() time.Time { return at }
			terms.started[0].Close()
			waitFor(t, "the exit", func() bool { return sessionOf(t, m, id).State == proto.StateExited })
			m.clock = func() time.Time { return at.Add(endedWithHost) }
			m.Stop()
		}},
		{"crash", func(*testing.T, *Manager, *fakeTerms, string) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			at := time.Now()
			f.clock = func() time.Time { return at }
			gone := f.start(t, proto.SessionStartParams{Name: "ended on its own"})
			f.terms.started[0].Close()
			f.waitState(t, gone.ID, proto.StateExited)
			lead := f.start(t, proto.SessionStartParams{Name: "lead"})
			f.clock = func() time.Time { return at.Add(time.Hour) }
			f.Stop()
			f.terms.started[1].Close()

			again, terms := f.reopen(t)
			again.StartAgain(context.Background())
			if got := startedIDs(terms); !slices.Equal(got, []string{lead.ID}) {
				t.Fatalf("the first restart started %v, want only %s", got, lead.ID)
			}
			tc.stop(t, again, terms, lead.ID)

			third, terms3 := f.reopen(t)
			third.StartAgain(context.Background())
			if got := startedIDs(terms3); !slices.Equal(got, []string{lead.ID}) {
				t.Fatalf("the next start started %v, want only %s", got, lead.ID)
			}
		})
	}
}

// Sessions that could not start because Claude Code could not be run stay
// saved as running: it was missing, or the host stopped while its version was
// read. The host started after that starts them.
func TestSessionsStayToStartAgainWhenClaudeCannotRun(t *testing.T) {
	for _, tc := range []struct {
		name   string
		notice string
		spoil  func(t *testing.T, m *Manager, stop context.CancelFunc)
	}{
		{"Claude Code is missing", "Flockdeck did not start this session again: Claude Code was not found. " + NotFoundFix, func(t *testing.T, m *Manager, _ context.CancelFunc) {
			m.o.Program = filepath.Join(t.TempDir(), "no-claude-here")
		}},
		{"the host stops while the version is read", "", func(_ *testing.T, m *Manager, stop context.CancelFunc) {
			m.version.exe = ""
			m.version.read = func(ctx context.Context, _ string) (string, error) {
				stop()
				return "", ctx.Err()
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			a, b := f.start(t, proto.SessionStartParams{Name: "a"}), f.start(t, proto.SessionStartParams{Name: "b"})
			f.Stop()
			again, terms := f.reopen(t)
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			tc.spoil(t, again, stop)
			again.StartAgain(ctx)
			if len(terms.started) != 0 {
				t.Fatalf("started %v", startedIDs(terms))
			}
			for _, id := range []string{a.ID, b.ID} {
				if got := sessionOf(t, again, id).Notice; got != tc.notice {
					t.Errorf("a session says %q, want %q", got, tc.notice)
				}
			}
			again.Stop()
			third, terms3 := f.reopen(t)
			third.StartAgain(context.Background())
			if got := startedIDs(terms3); !slices.Equal(got, []string{a.ID, b.ID}) {
				t.Errorf("the next host started %v, want %v", got, []string{a.ID, b.ID})
			}
			// Started now, they no longer say why they were not.
			for _, id := range []string{a.ID, b.ID} {
				if got := sessionOf(t, third, id).Notice; got != "" {
					t.Errorf("a started session says %q", got)
				}
			}
		})
	}
}

// A session stopped before Claude took its first prompt, as a helper held at
// the folder trust question is, is started again with that prompt: with no
// conversation stored there is nothing to resume, and the task would be lost.
// Once the prompt is taken it is not given again.
func TestAPromptNotYetTakenIsGivenAgainAfterARestart(t *testing.T) {
	for _, tc := range []struct {
		name  string
		taken bool
		want  []string
	}{
		{"not taken", false, []string{"--", "write the tests"}},
		{"taken", true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			s := f.start(t, proto.SessionStartParams{Prompt: "write the tests"})
			if tc.taken {
				f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "write the tests"})
			}
			f.Stop()
			again, terms := f.reopen(t)
			again.StartAgain(context.Background())
			if len(terms.started) != 1 {
				t.Fatalf("started %d", len(terms.started))
			}
			argv := terms.started[0].spec.Argv
			var prompt []string
			if i := slices.Index(argv, "--"); i >= 0 {
				prompt = argv[i:]
			}
			if !slices.Equal(prompt, tc.want) {
				t.Errorf("started again with %q", argv)
			}
		})
	}
}

// A session the host stopped in the middle of a turn, as an update does, is
// started again with a notice that the turn stopped part way, and one at
// rest is not; the notice goes once the session is prompted.
func TestASessionCutShortByARestartSaysSo(t *testing.T) {
	f := newFixture(t)
	busy := f.start(t, proto.SessionStartParams{Name: "busy"})
	f.Apply(busy.ID, busy.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	rest := f.start(t, proto.SessionStartParams{Name: "rest"})
	f.Apply(rest.ID, rest.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	f.Apply(rest.ID, rest.LaunchID, Event{Name: "Stop"})
	f.conversations(t, [2]string{busy.ConversationID, `{"type":"user","message":{"content":"go"}}`},
		[2]string{rest.ConversationID, `{"type":"user","message":{"content":"go"}}`})
	f.Stop()

	again, _ := f.reopen(t)
	again.StartAgain(context.Background())
	if got := sessionOf(t, again, busy.ID).Notice; got != cutNotice {
		t.Errorf("the session cut short says %q", got)
	}
	if got := sessionOf(t, again, rest.ID).Notice; got != "" {
		t.Errorf("the session at rest says %q", got)
	}
	s := sessionOf(t, again, busy.ID)
	again.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "carry on"})
	if got := sessionOf(t, again, busy.ID).Notice; got != "" {
		t.Errorf("after a prompt it says %q", got)
	}
}

// A session held at a question before it starts, the folder trust question
// say, does not hold up the next one: the user answers it in their own time.
func TestStartAgainMovesOnFromASessionHeldAtAQuestion(t *testing.T) {
	f := newFixture(t)
	a, b := f.start(t, proto.SessionStartParams{Name: "a"}), f.start(t, proto.SessionStartParams{Name: "b"})
	f.Stop()
	again, _ := f.reopen(t)
	screens := &screenTerms{}
	again.o.Terminals = screens
	again.again = time.Hour
	finish := runAgain(again)
	waitFor(t, "a to start", func() bool { return sessionOf(t, again, a.ID).State == proto.StateStarting })
	screens.started[0].out <- []byte("Quick safety check: Is this a project you created or one you trust?\r\n❯ 1. Yes, I trust this folder")
	waitFor(t, "b to start", func() bool { return sessionOf(t, again, b.ID).State == proto.StateStarting })
	started(t, again, b.ID)
	finish(t)
}

// A launch whose first hook comes before StartAgain looks for it, as StartAgain
// takes the lock again after the start, does not hold up the next session.
func TestAHookBeforeStartAgainLooksDoesNotHoldItUp(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	f.Stop()
	again, _ := f.reopen(t)
	x, old, err := again.claim(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := again.restart(context.Background(), x, old, 0, 0, againStart); err != nil {
		t.Fatal(err)
	}
	started(t, again, s.ID)
	again.mu.Lock()
	begun := x.begun
	again.mu.Unlock()
	select {
	case <-begun:
	default:
		t.Error("the launch has begun, but what StartAgain waits on is not closed")
	}
}

// A session whose conversation is no longer stored starts fresh, and says so;
// one stored is resumed, and one in which nothing was said has nothing to
// lose. Once something is said in the fresh one, the notice goes.
func TestASessionWhoseConversationIsGoneSaysItStartedFresh(t *testing.T) {
	const fresh = "The conversation was no longer stored, so this session started fresh."
	for _, tc := range []struct {
		name         string
		said, stored bool
		resume       bool
		notice       string
	}{
		{"said and gone", true, false, false, fresh},
		// Its turn was under way as the host stopped.
		{"said and stored", true, true, true, cutNotice},
		{"nothing said", false, false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			s := f.start(t, proto.SessionStartParams{})
			if tc.said {
				f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "add a retry button"})
			}
			if tc.stored {
				f.conversations(t, [2]string{s.ID, `{"type":"user","message":{"content":"add a retry button"}}`})
			}
			f.Stop()
			again, terms := f.reopen(t)
			again.StartAgain(context.Background())
			if len(terms.started) != 1 {
				t.Fatalf("started %d", len(terms.started))
			}
			if got := slices.Contains(terms.started[0].spec.Argv, "--resume"); got != tc.resume {
				t.Errorf("resumed %v, want %v", got, tc.resume)
			}
			got := sessionOf(t, again, s.ID)
			if got.Notice != tc.notice {
				t.Fatalf("says %q, want %q", got.Notice, tc.notice)
			}
			again.Apply(s.ID, got.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "start over"})
			if got := sessionOf(t, again, s.ID).Notice; got != "" {
				t.Errorf("after a prompt it still says %q", got)
			}
		})
	}
}

// A session whose Claude Code ends unexpectedly once it has begun reads as
// about to start again, then starts again resuming its conversation and says
// why; one that keeps ending is left stopped after reviveLimit starts, saying
// so. One whose Claude Code the user ends, with exit code 0, stays stopped, and
// so does one that ends before it begins, which starting again would not mend.
func TestASessionWhoseClaudeEndsUnexpectedlyIsStartedAgain(t *testing.T) {
	f := newFixture(t)
	f.reviveAfter = 50 * time.Millisecond
	end := func(n, code int) {
		t.Helper()
		term := f.terms.started[n]
		term.code = code
		term.Close()
	}
	s := f.start(t, proto.SessionStartParams{Name: "crashes"})
	for i := range reviveLimit {
		started(t, f.Manager, s.ID)
		end(i, 1)
		waitFor(t, "the session to read as starting again", func() bool { return f.get(t, s.ID).Resuming })
		waitFor(t, "the session to start again", func() bool { return f.terms.launches() == i+2 })
		waitFor(t, "the notice", func() bool { return strings.Contains(f.get(t, s.ID).Notice, "started it again") })
		if got := f.get(t, s.ID); got.Resuming || got.State != proto.StateStarting {
			t.Fatalf("started again as %+v", got)
		}
	}
	started(t, f.Manager, s.ID)
	end(reviveLimit, 1)
	f.waitState(t, s.ID, proto.StateExited)
	time.Sleep(200 * time.Millisecond)
	if got := f.get(t, s.ID); len(f.terms.started) != reviveLimit+1 || got.Resuming || !strings.Contains(got.Notice, "left this session stopped") {
		t.Fatalf("after %d unexpected ends, %d launches and %+v", reviveLimit+1, len(f.terms.started), got)
	}

	for _, c := range []struct {
		name  string
		begun bool
		code  int
	}{{"ended by /exit", true, 0}, {"ended before it began", false, 1}} {
		x := f.start(t, proto.SessionStartParams{Name: c.name})
		n := len(f.terms.started) - 1
		if c.begun {
			started(t, f.Manager, x.ID)
		}
		end(n, c.code)
		f.waitState(t, x.ID, proto.StateExited)
		time.Sleep(200 * time.Millisecond)
		if got := f.get(t, x.ID); len(f.terms.started) != n+1 || got.Resuming {
			t.Errorf("%s: started again, or reads as about to: %+v", c.name, got)
		}
	}
}

// A session ended, or started by hand, while it waits to start again after an
// unexpected end is not started a second time.
func TestASessionEndedOrRestartedWhileItWaitsIsNotStartedAgain(t *testing.T) {
	f := newFixture(t)
	f.reviveAfter = 100 * time.Millisecond
	ended := f.start(t, proto.SessionStartParams{Name: "ended"})
	byHand := f.start(t, proto.SessionStartParams{Name: "by hand"})
	for i, id := range []string{ended.ID, byHand.ID} {
		started(t, f.Manager, id)
		f.terms.started[i].code = 1
		f.terms.started[i].Close()
		waitFor(t, "the session to read as starting again", func() bool { return f.get(t, id).Resuming })
	}
	if err := f.End(ended.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Restart(context.Background(), byHand.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if len(f.terms.started) != 3 {
		t.Errorf("%d launches, want the two first and the one by hand", len(f.terms.started))
	}
}

// stopsHost is a host's terminals as it stops: a start finds the host
// stopping, as a quit or sign-out that comes while a session is being started
// again does, and fails. The manager holds its lock as it starts one.
type stopsHost struct{ m *Manager }

func (s stopsHost) Start(term.Spec) (Terminal, error) {
	s.m.stopping = true
	return nil, errors.New("shutting down")
}

// A session whose Claude Code ended unexpectedly, with the host stopping
// while it is started again, is left to the next host, which starts it.
func TestASessionStartedAgainAsTheHostStopsIsLeftToTheNextHost(t *testing.T) {
	f := newFixture(t)
	f.reviveAfter = 50 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{Name: "crashes"})
	started(t, f.Manager, s.ID)
	f.o.Terminals = stopsHost{f.Manager}
	f.terms.started[0].code = 1
	f.terms.started[0].Close()
	waitFor(t, "the host to stop", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.stopping
	})
	time.Sleep(100 * time.Millisecond)
	next, terms := f.reopen(t)
	if got := sessionOf(t, next, s.ID); !got.Resuming || got.Notice != "" {
		t.Fatalf("the next host has it as %+v", got)
	}
	next.StartAgain(context.Background())
	if got := startedIDs(terms); len(terms.started) != 1 {
		t.Errorf("the next host started %v", got)
	}
}

// A session whose folder was removed while it ran, as by git worktree remove
// or by hand, is not started in a folder that is gone: after an unexpected
// end it is left stopped, saying why, and a restart by hand is refused,
// saying why, where both said only that Claude could not be started.
func TestASessionWhoseFolderIsGoneIsNotStartedInIt(t *testing.T) {
	f := newFixtureAt(t, filepath.Join(t.TempDir(), "tree"))
	if err := os.Mkdir(f.root, 0o755); err != nil {
		t.Fatal(err)
	}
	f.reviveAfter = 50 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{Name: "in a removed tree"})
	started(t, f.Manager, s.ID)
	if err := os.RemoveAll(f.root); err != nil {
		t.Fatal(err)
	}
	f.terms.started[0].code = 1
	f.terms.started[0].Close()
	want := "Flockdeck did not start this session again: its folder is gone."
	waitFor(t, "the notice", func() bool { return f.get(t, s.ID).Notice == want })
	if n := f.terms.launches(); n != 1 {
		t.Fatalf("%d launches, want only the first", n)
	}
	_, err := f.Restart(context.Background(), s.ID)
	if pe, ok := errors.AsType[*proto.Error](err); !ok || pe.Code != proto.CodeNotFound || pe.Message != "its folder is gone" {
		t.Fatalf("the restart gave %v", err)
	}
	if n := f.terms.launches(); n != 1 {
		t.Fatalf("%d launches after the restart, want only the first", n)
	}
}

// Sessions whose Claude Code ended together, as when the computer ran out of
// memory and ended them, start again one at a time, each once the last has
// begun, and not when the computer has no memory for them: they are left
// stopped, saying why. (A host starting its sessions again after a restart
// does not ask: see TestSessionsStartAgainAfterARestartWhenMemoryIsLow.)
func TestSessionsThatEndTogetherStartAgainOneAtATime(t *testing.T) {
	f := newFixture(t)
	f.reviveAfter = 10 * time.Millisecond
	f.again = time.Hour
	a := f.start(t, proto.SessionStartParams{Name: "a"})
	b := f.start(t, proto.SessionStartParams{Name: "b"})
	for i, id := range []string{a.ID, b.ID} {
		started(t, f.Manager, id)
		f.terms.started[i].code = 1
	}
	f.terms.started[0].Close()
	f.terms.started[1].Close()
	waitFor(t, "the first to start again", func() bool { return f.terms.launches() == 3 })
	time.Sleep(200 * time.Millisecond)
	if n := f.terms.launches(); n != 3 {
		t.Fatalf("%d launches before the first started again had begun, want 3", n)
	}
	first := a.ID
	if f.get(t, b.ID).TermID == f.terms.started[2].ID() {
		first = b.ID
	}
	started(t, f.Manager, first)
	waitFor(t, "the second to start again", func() bool { return f.terms.launches() == 4 })

	// With no memory for them, neither starts.
	low := &lowMemory{}
	f.o.Memory = low
	for i, id := range []string{a.ID, b.ID} {
		started(t, f.Manager, id)
		f.terms.started[2+i].code = 1
	}
	f.terms.started[2].Close()
	f.terms.started[3].Close()
	want := "Flockdeck did not start this session again: This machine has 1.0 GB free. Each Claude Code session uses about 400 MB."
	for _, id := range []string{a.ID, b.ID} {
		waitFor(t, "the memory notice", func() bool { return f.get(t, id).Notice == want })
	}
	if n := f.terms.launches(); n != 4 {
		t.Fatalf("%d launches with no memory for them, want the four before", n)
	}
}

// A session left stopped says why in plain words: an error Go words for logs,
// such as a folder it may not read, is said with what to do.
func TestASessionLeftStoppedSaysWhyPlainly(t *testing.T) {
	err := fmt.Errorf("starting the terminal: %w", &fs.PathError{Op: "open", Path: "/work/app", Err: fs.ErrPermission})
	want := "Flockdeck did not start this session again: starting the terminal: Flockdeck is not allowed to read /work/app. Check its permissions, then try again."
	if got := notStarted(reason(err)); got != want {
		t.Errorf("notice =\n  %q\nwant\n  %q", got, want)
	}
}

// A window whose host has stopped answering counts the sessions a restart
// would stop and resume from sessions.json (state.LiveSessions). It reads
// what this package writes: a running session counts, an ended one not.
func TestTheLiveSessionsAWindowCountsAreTheRunningOnes(t *testing.T) {
	f := newFixture(t)
	f.start(t, proto.SessionStartParams{Name: "running"})
	ended := f.start(t, proto.SessionStartParams{Name: "ended"})
	if err := f.End(ended.ID); err != nil {
		t.Fatal(err)
	}
	f.written()
	if n, err := state.LiveSessions(f.o.StateDir); n != 1 || err != nil {
		t.Fatalf("LiveSessions = %d, %v", n, err)
	}
}
