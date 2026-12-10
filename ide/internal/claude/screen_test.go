package claude

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/proto"
)

// screenTerm is a fake terminal whose output a test writes.
type screenTerm struct {
	*fakeTerm
	out chan []byte
}

func (s *screenTerm) Output() OutputReader { return screenReader{s} }

type screenReader struct{ s *screenTerm }

func (r screenReader) Next(ctx context.Context) ([]byte, error) {
	select {
	case p := <-r.s.out:
		return p, nil
	case <-r.s.done:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (screenReader) Close() {}

type screenTerms struct{ started []*screenTerm }

func (f *screenTerms) Start(s term.Spec) (Terminal, error) {
	t := &screenTerm{fakeTerm: &fakeTerm{id: id.New(4), done: make(chan struct{}), spec: s}, out: make(chan []byte)}
	f.started = append(f.started, t)
	return t, nil
}

func waitState(t *testing.T, f *fixture, id string, want proto.SessionState, within time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if f.get(t, id).State == want {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestEscDuringAReplyGoesIdleOnceTheScreenIsQuiet(t *testing.T) {
	f := newFixture(t)
	terms := &screenTerms{}
	f.o.Terminals = terms
	f.quiet = 50 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	launch := f.get(t, s.ID).LaunchID
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "write a poem"})
	out := terms.started[0].out

	out <- []byte("\x1b[2K\x1b[38;5;174m✻ Pondering… (3s · esc to interrupt)\x1b[39m")
	out <- []byte("\r\n  \x1b[2m⎿ \x1b[0m \x1b[31mInterrupted\x1b[39m · What should Claude do instead?\r\n")
	if !waitState(t, f, s.ID, proto.StateIdle, 2*time.Second) {
		t.Fatalf("state %s after Interrupted and a quiet screen", f.get(t, s.ID).State)
	}
}

func TestInterruptedWhileOutputGoesOnStaysWorking(t *testing.T) {
	f := newFixture(t)
	terms := &screenTerms{}
	f.o.Terminals = terms
	f.quiet = 100 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	launch := f.get(t, s.ID).LaunchID
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "explain"})
	out := terms.started[0].out

	out <- []byte("the word Interrupted in a reply\r\n")
	// The spinner keeps drawing more often than the quiet window.
	for range 10 {
		time.Sleep(30 * time.Millisecond)
		out <- []byte("\x1b[2K✻ Thinking…")
	}
	if got := f.get(t, s.ID).State; got != proto.StateWorking {
		t.Fatalf("state %s while output went on", got)
	}
	// The turn ends normally; a later quiet screen changes nothing.
	f.Apply(s.ID, launch, Event{Name: "Stop"})
	time.Sleep(200 * time.Millisecond)
	if got := f.get(t, s.ID).State; got != proto.StateFinished {
		t.Fatalf("state %s after Stop", got)
	}
}

func TestAQuietScreenWithoutInterruptedStaysWorking(t *testing.T) {
	f := newFixture(t)
	terms := &screenTerms{}
	f.o.Terminals = terms
	f.quiet = 30 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	launch := f.get(t, s.ID).LaunchID
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "explain"})
	terms.started[0].out <- []byte("✻ Thinking…")
	time.Sleep(150 * time.Millisecond)
	if got := f.get(t, s.ID).State; got != proto.StateWorking {
		t.Fatalf("state %s", got)
	}
}

func TestStripEscapes(t *testing.T) {
	got := stripEscapes([]byte("\x1b[31mInter\x1b[1;2Hrupted\x1b]0;title\x07 ok\x1bM"))
	if got != "Interrupted ok" {
		t.Fatalf("got %q", got)
	}
}

// A session whose spawn the user is asked about waits on the user.
func TestASessionAskingToStartAHelperIsWaiting(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	launch := f.get(t, s.ID).LaunchID
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "split the work"})
	f.Apply(s.ID, launch, Event{Name: "PreToolUse", ToolName: "mcp__flockdeck__spawn"})

	f.Asking(s.ID, true)
	got := f.get(t, s.ID)
	if got.State != proto.StateWaiting || got.WaitingFor != proto.WaitSpawn || got.Tool != "mcp__flockdeck__spawn" {
		t.Fatalf("while asked: %+v", got)
	}
	// A subagent's event in the meantime does not end the wait.
	f.Apply(s.ID, launch, Event{Name: "SubagentStart", AgentID: "a1"})
	if got := f.get(t, s.ID); got.State != proto.StateWaiting {
		t.Fatalf("after a subagent event: %s", got.State)
	}
	f.Asking(s.ID, false)
	got = f.get(t, s.ID)
	if got.State != proto.StateWorking || got.Tool != "mcp__flockdeck__spawn" {
		t.Fatalf("after the answer: %+v", got)
	}
	// An answer after the turn moved on changes nothing.
	f.Apply(s.ID, launch, Event{Name: "Stop"})
	f.Asking(s.ID, false)
	if got := f.get(t, s.ID); got.State != proto.StateFinished {
		t.Fatalf("late answer: %s", got.State)
	}
}

// Yes at the desk sends no hook until the command ends; the screen shows the
// work going on, which is working, not waiting.
func TestACommandApprovedAtTheDeskIsWorking(t *testing.T) {
	f := newFixture(t)
	terms := &screenTerms{}
	f.o.Terminals = terms
	f.quiet = 50 * time.Millisecond
	f.going = 150 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	launch := f.get(t, s.ID).LaunchID
	out := terms.started[0].out
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "run the tests"})
	f.Apply(s.ID, launch, Event{Name: "PreToolUse", ToolName: "Bash"})
	f.Apply(s.ID, launch, Event{Name: "PermissionRequest", ToolName: "Bash"})
	out <- []byte("\x1b[2KDo you want to proceed?\r\n❯ 1. Yes\r\n  2. No (esc)\r\n")
	time.Sleep(200 * time.Millisecond)
	if got := f.get(t, s.ID); got.State != proto.StateWaiting {
		t.Fatalf("at the dialog: %s", got.State)
	}
	// Yes: the dialog goes and the spinner draws for as long as the command runs.
	out <- []byte("\x1b[2K✻ Running… (0s · esc to interrupt)")
	for i := range 8 {
		time.Sleep(30 * time.Millisecond)
		out <- []byte{"|/-\\"[i%4]}
	}
	got := f.get(t, s.ID)
	if got.State != proto.StateWorking || got.Tool != "Bash" {
		t.Fatalf("while the approved command runs: %+v", got)
	}
}

// A dialog that is typed into, or drawn once more, is still waiting.
func TestTypingAtADialogIsStillWaiting(t *testing.T) {
	f := newFixture(t)
	terms := &screenTerms{}
	f.o.Terminals = terms
	f.going = 100 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	launch := f.get(t, s.ID).LaunchID
	out := terms.started[0].out
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "run the tests"})
	f.Apply(s.ID, launch, Event{Name: "PermissionRequest", ToolName: "Bash"})
	for _, c := range "no, use make test" {
		time.Sleep(15 * time.Millisecond)
		out <- []byte(string(c))
	}
	if got := f.get(t, s.ID); got.State != proto.StateWaiting {
		t.Fatalf("typing at the dialog: %s", got.State)
	}
}

// The notice of an earlier turn, still in the text carried between chunks, does
// not end the next one.
func TestAnEarlierInterruptDoesNotEndTheNextTurn(t *testing.T) {
	f := newFixture(t)
	terms := &screenTerms{}
	f.o.Terminals = terms
	f.quiet = 50 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	launch := f.get(t, s.ID).LaunchID
	out := terms.started[0].out
	f.Apply(s.ID, launch, Event{Name: "SessionStart", Source: "startup"})
	out <- []byte("\x1b[31mInterrupted\x1b[39m · What should Claude do instead?\r\n")
	out <- []byte("\x1b[?25h") // taken only once the notice has been read while idle
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "go on"})
	out <- []byte("\x1b[2K")
	if waitState(t, f, s.ID, proto.StateIdle, 300*time.Millisecond) {
		t.Fatal("the last turn's notice made the new turn idle")
	}
}
