package claude

import (
	"context"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func typedInto(t *testing.T, term *fakeTerm) string {
	t.Helper()
	select {
	case s := <-term.typed:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was typed")
		return ""
	}
}

func nothingTyped(t *testing.T, term *fakeTerm, wait time.Duration) {
	t.Helper()
	select {
	case s := <-term.typed:
		t.Fatalf("typed %q", s)
	case <-time.After(wait):
	}
}

// A prompt queued while Claude works is typed once the turn ends, as a paste
// and then Enter, and then it is no longer queued.
func TestAQueuedPromptIsTypedWhenTheTurnEnds(t *testing.T) {
	f := newFixture(t)
	f.typeAfter = 10 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	term := f.terms.started[0]
	launch := f.get(t, s.ID).LaunchID
	f.Apply(s.ID, launch, Event{Name: "SessionStart"})
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "fix the build"})
	if got, err := f.Queue(s.ID, "  now run\r\nthe tests\x1b[201~\x03  ", nil); err != nil || got.Queued != "now run\rthe tests[201~" {
		t.Fatalf("Queue = %q, %v", got.Queued, err)
	}
	nothingTyped(t, term, 50*time.Millisecond)
	// A question is not answered with it.
	f.Apply(s.ID, launch, Event{Name: "PreToolUse", ToolName: "AskUserQuestion"})
	nothingTyped(t, term, 50*time.Millisecond)
	f.Apply(s.ID, launch, Event{Name: "PostToolUse", ToolName: "AskUserQuestion"})
	f.Apply(s.ID, launch, Event{Name: "Stop"})
	if got := typedInto(t, term); got != "\x1b[200~now run\rthe tests[201~\x1b[201~" {
		t.Errorf("typed %q", got)
	}
	if got := typedInto(t, term); got != "\r" {
		t.Errorf("then %q", got)
	}
	if got := f.get(t, s.ID).Queued; got != "" {
		t.Errorf("still queued %q", got)
	}
}

// A turn that starts before the prompt is typed, from the terminal say, keeps
// it for the end of that turn; one taken away is never typed.
func TestAQueuedPromptWaitsForTheNextPromptAndCanBeTakenAway(t *testing.T) {
	f := newFixture(t)
	f.typeAfter = 100 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	term := f.terms.started[0]
	launch := f.get(t, s.ID).LaunchID
	f.Apply(s.ID, launch, Event{Name: "SessionStart"})
	if _, err := f.Queue(s.ID, "first", nil); err != nil {
		t.Fatal(err)
	}
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "typed at the desk"})
	nothingTyped(t, term, 200*time.Millisecond)
	f.Apply(s.ID, launch, Event{Name: "Stop"})
	if got := typedInto(t, term); !strings.Contains(got, "first") {
		t.Fatalf("typed %q", got)
	}
	typedInto(t, term)

	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "first"})
	if _, err := f.Queue(s.ID, "second", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Queue(s.ID, " ", nil); err != nil || got.Queued != "" {
		t.Fatalf("Queue blank = %q, %v", got.Queued, err)
	}
	f.Apply(s.ID, launch, Event{Name: "Stop"})
	nothingTyped(t, term, 300*time.Millisecond)
}

// A queued prompt is kept for the next host, and one too long is refused.
func TestAQueuedPromptIsKeptAndHasALimit(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	if _, err := f.Queue(s.ID, strings.Repeat("a", maxQueued+1), nil); err == nil {
		t.Error("a prompt over the limit was queued")
	}
	if _, err := f.Queue("gone", "a", nil); err == nil {
		t.Error("queued to a session that is not there")
	}
	if _, err := f.Queue(s.ID, "after the restart", nil); err != nil {
		t.Fatal(err)
	}
	f.written()
	m, err := New(Options{StateDir: f.o.StateDir, Log: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.List(); len(got) != 1 || got[0].Queued != "after the restart" {
		t.Errorf("after a restart %+v", got)
	}
}

// A prompt queued in one conversation is not typed into another: /clear, or a
// restart that could not resume it, starts a new one, and the prompt goes.
func TestAQueuedPromptIsNotTypedIntoAnotherConversation(t *testing.T) {
	f := newFixture(t)
	f.typeAfter = 10 * time.Millisecond
	s := f.start(t, proto.SessionStartParams{})
	term := f.terms.started[0]
	launch := f.get(t, s.ID).LaunchID
	f.Apply(s.ID, launch, Event{Name: "SessionStart"})
	f.Apply(s.ID, launch, Event{Name: "UserPromptSubmit", Prompt: "fix the build"})
	if _, err := f.Queue(s.ID, "now run the tests", nil); err != nil {
		t.Fatal(err)
	}
	f.Apply(s.ID, launch, Event{Name: "SessionStart", Source: "clear", SessionID: "6f1c2a4e-0b7d-4c3e-9a51-2d8e7f6a1b90"})
	nothingTyped(t, term, 100*time.Millisecond)
	got := f.get(t, s.ID)
	if got.Queued != "" {
		t.Errorf("still queued %q in the new conversation", got.Queued)
	}
	if !strings.Contains(got.Notice, queuedDropped) {
		t.Errorf("the prompt went without a word: notice %q", got.Notice)
	}
}

// Two devices queue a prompt for one session from the same view of it: the
// first is queued, and the second is refused and told why, not queued over
// it. One that adds to a prompt sent meanwhile is refused too, so the prompt
// is not sent twice.
func TestASecondDevicesQueueDoesNotReplaceTheFirsts(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{Name: "lead"})
	f.Apply(s.ID, f.get(t, s.ID).LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	saw := ""
	if _, err := f.Queue(s.ID, "from the desk", &saw); err != nil {
		t.Fatal(err)
	}
	_, err := f.Queue(s.ID, "from the phone", &saw)
	if err == nil || !strings.Contains(err.Error(), "changed on another device meanwhile") {
		t.Fatalf("the second queue: %v", err)
	}
	if got := f.get(t, s.ID).Queued; got != "from the desk" {
		t.Fatalf("queued %q", got)
	}

	saw = "from the desk"
	if _, err := f.Queue(s.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Queue(s.ID, "from the desk\r\ralso this", &saw); err == nil || !strings.Contains(err.Error(), "sent or taken away meanwhile") {
		t.Fatalf("adding to a prompt gone meanwhile: %v", err)
	}
	if got := f.get(t, s.ID).Queued; got != "" {
		t.Fatalf("queued %q", got)
	}
}

// A prompt queued while a move waits for the turn is typed on the provider
// moved to, not into the process the move ends.
func TestAQueuedPromptWaitsForAMoveAfterTheTurn(t *testing.T) {
	f := newFixture(t)
	f.typeAfter = 200 * time.Millisecond
	f.o.Providers, f.o.Limits = &fakeProviders{}, &fakeLimits{}
	s := f.start(t, proto.SessionStartParams{})
	f.conversations(t, [2]string{s.ConversationID, `{"type":"user","message":{"content":"go"}}`})
	old := f.terms.started[0]
	f.Apply(s.ID, s.LaunchID, Event{Name: "SessionStart"})
	f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	if _, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: "local", AfterTurn: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Queue(s.ID, "now the tests", nil); err != nil {
		t.Fatal(err)
	}
	f.Apply(s.ID, s.LaunchID, Event{Name: "Stop"})
	f.mu.Lock()
	live, _ := f.find(s.ID)
	typing := live.typing
	f.mu.Unlock()
	if typing {
		t.Error("the prompt was to be typed into the process the move ends")
	}
	waitFor(t, "the move", func() bool { return f.get(t, s.ID).Provider == "local" })
	nothingTyped(t, old, 50*time.Millisecond)
	moved := f.get(t, s.ID)
	f.Apply(s.ID, moved.LaunchID, Event{Name: "SessionStart"})
	if got := typedInto(t, f.terms.started[1]); got != "\x1b[200~now the tests\x1b[201~" {
		t.Errorf("typed %q on the new provider", got)
	}
}
