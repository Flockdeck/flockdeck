package claude

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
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
	lag chan struct{} // a send makes the reader fall behind
	// refuse makes attaching fail, as a full budget does.
	refuse atomic.Bool
	// attached counts the readers attached.
	attached atomic.Int32
}

func (s *screenTerm) Output(term.Budget) (OutputReader, int, error) {
	if s.refuse.Load() {
		return nil, 0, errors.New("no room")
	}
	s.attached.Add(1)
	return screenReader{s}, 0, nil
}

type screenReader struct{ s *screenTerm }

func (r screenReader) Next(ctx context.Context) ([]byte, error) {
	select {
	case p := <-r.s.out:
		return p, nil
	case <-r.s.lag:
		return nil, term.ErrLagged
	case <-r.s.done:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (screenReader) Close() {}

type screenTerms struct{ started []*screenTerm }

func (f *screenTerms) Start(s term.Spec) (Terminal, error) {
	t := &screenTerm{fakeTerm: &fakeTerm{id: id.New(4), done: make(chan struct{}), spec: s, typed: make(chan string, 16)}, out: make(chan []byte), lag: make(chan struct{})}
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

// chunks is a reader that returns its chunks in order, then its end.
type chunks struct {
	list   [][]byte
	end    error
	closed bool
}

func (c *chunks) Next(context.Context) ([]byte, error) {
	if len(c.list) == 0 {
		return nil, c.end
	}
	p := c.list[0]
	c.list = c.list[1:]
	return p, nil
}

func (c *chunks) Close() { c.closed = true }

// attaches hands out readers in turn, each with its replay length, failing
// with refuse first if it is set.
type attaches struct {
	readers []*chunks
	replays []int
	refuse  int
	budgets int
}

func (a *attaches) Output(b term.Budget) (OutputReader, int, error) {
	if b != nil {
		a.budgets++
	}
	if a.refuse > 0 {
		a.refuse--
		return nil, 0, errScreensFull
	}
	r, n := a.readers[0], a.replays[0]
	a.readers, a.replays = a.readers[1:], a.replays[1:]
	return r, n, nil
}

// A reader that falls behind is attached again and goes on after the replay;
// one refused room is tried again.
func TestTheScreenReaderComesBackAfterFallingBehind(t *testing.T) {
	first := &chunks{list: [][]byte{[]byte("one")}, end: term.ErrLagged}
	second := &chunks{list: [][]byte{[]byte("rep"), []byte("lay|two")}, end: io.EOF}
	a := &attaches{readers: []*chunks{first, second}, replays: []int{0, 7}, refuse: 2}
	budget := &screenBudget{}
	s := &screenOutput{o: a, budget: budget.reserve, retry: time.Millisecond}
	var got []string
	for {
		p, err := s.Next(context.Background())
		if err != nil {
			if err != io.EOF {
				t.Fatal(err)
			}
			break
		}
		got = append(got, string(p))
	}
	if strings.Join(got, ",") != "one,two" {
		t.Fatalf("read %q", got)
	}
	if !first.closed || a.budgets != 4 {
		t.Fatalf("closed %v, budgets passed %d", first.closed, a.budgets)
	}
	s.Close()
	if !second.closed {
		t.Fatal("the last reader was left open")
	}
}

func TestTheScreenBudgetIsShared(t *testing.T) {
	b := &screenBudget{max: 100}
	one, err := b.reserve(60)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.reserve(60); err == nil {
		t.Fatal("held 120 of 100")
	}
	one()
	one()
	if _, err := b.reserve(100); err != nil || b.held != 100 {
		t.Fatalf("after a release: %v, held %d", err, b.held)
	}
}

// A watcher that saw "Interrupted" and then could not attach again for want of
// room took the time without a reader for a quiet screen, and marked a session
// idle that may have gone on working.
func TestNoReaderIsNotAQuietScreen(t *testing.T) {
	f := newFixture(t)
	terms := &screenTerms{}
	f.o.Terminals = terms
	f.quiet = 50 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	launch := f.get(t, s.ID).LaunchID
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "write"})
	st := terms.started[0]
	waitFor(t, "the watcher to attach", func() bool { return st.attached.Load() > 0 })
	st.refuse.Store(true)
	st.out <- []byte("\x1b[31mInterrupted\x1b[39m · What should Claude do instead?\r\n")
	st.lag <- struct{}{}
	if waitState(t, f, s.ID, proto.StateIdle, 300*time.Millisecond) {
		t.Fatal("marked idle while no reader was attached")
	}
	// Attached again, the next interrupt is seen as before.
	st.refuse.Store(false)
	select {
	case st.out <- []byte("\x1b[31mInterrupted\x1b[39m\r\n"):
	case <-time.After(2 * time.Second):
		t.Fatal("the watcher did not attach again")
	}
	if !waitState(t, f, s.ID, proto.StateIdle, 2*time.Second) {
		t.Fatalf("state %s after attaching again and an interrupt", f.get(t, s.ID).State)
	}
}

// panickyTerms start terminals whose screen cannot be read without a panic.
type panickyTerms struct{ screenTerms }

type panickyTerm struct{ *screenTerm }

func (panickyTerm) Output(term.Budget) (OutputReader, int, error) { panic("a reader's bug") }

func (f *panickyTerms) Start(s term.Spec) (Terminal, error) {
	t, err := f.screenTerms.Start(s)
	return panickyTerm{t.(*screenTerm)}, err
}

// A session whose screen watcher ends on a panic says so, and keeps saying
// so past the next prompt, until it is started again: its waiting and
// finished states no longer follow its screen. In a goroutine of its own the
// panic ended the host.
func TestASessionWhoseScreenIsNoLongerFollowedSaysSo(t *testing.T) {
	f := newFixture(t)
	f.o.Terminals = &panickyTerms{}
	s := f.start(t, proto.SessionStartParams{})
	deadline := time.Now().Add(5 * time.Second)
	for f.get(t, s.ID).Notice != screenLostNotice {
		if time.Now().After(deadline) {
			t.Fatalf("notice %q", f.get(t, s.ID).Notice)
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.Apply(s.ID, f.get(t, s.ID).LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go on"})
	if got := f.get(t, s.ID).Notice; got != screenLostNotice {
		t.Errorf("after a prompt the notice is %q", got)
	}
}
