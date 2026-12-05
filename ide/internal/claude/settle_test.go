package claude

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func (f *cardsFixture) post(payload, event string) {
	f.run(context.Background(), strings.Replace(payload, "PermissionRequest", event, 1), nil, false)
}

func (f *cardsFixture) allow(t *testing.T, h *heldHook) {
	t.Helper()
	if _, err := f.Answer(proto.RequestAnswerParams{ID: h.id, Decision: proto.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
}

func (f *cardsFixture) want(t *testing.T, h *heldHook, o proto.Outcome) {
	t.Helper()
	if got := f.outcome(t, h.id); got != o {
		t.Fatalf("outcome %s, want %s", got, o)
	}
}

const fromSubagent = `{"hook_event_name":"PermissionRequest","agent_id":"a1","tool_name":"Write","tool_input":{"file_path":"s","content":"ok"}}`

// A background subagent can still be asking when the main turn ends.
func TestTheTurnEndingKeepsHeldRequests(t *testing.T) {
	for _, event := range []string{"Stop", "StopFailure", "UserPromptSubmit"} {
		f := newCards(t, time.Minute)
		f.env(t)
		h := f.ask(t, fromSubagent)
		f.post(`{"hook_event_name":"PermissionRequest"}`, event)
		f.want(t, h, proto.OutcomeOpen)
		if got := f.get(t, f.s.ID).State; event != "UserPromptSubmit" && got != proto.StateWaiting {
			t.Fatalf("%s: session is %s", event, got)
		}
		f.allow(t, h)
		f.want(t, h, proto.OutcomeSent)
	}
}

func TestSentDoesNotStick(t *testing.T) {
	f := newCards(t, time.Minute)
	f.env(t)

	interrupted := f.ask(t, write)
	f.allow(t, interrupted)
	f.post(strings.Replace(write, `{`, `{"is_interrupt":true,`, 1), "PostToolUseFailure")
	f.want(t, interrupted, proto.OutcomeUnknown)

	ended := f.ask(t, strings.Replace(write, `"a"`, `"b"`, 1))
	f.allow(t, ended)
	f.post(`{"hook_event_name":"PermissionRequest"}`, "Stop")
	f.want(t, ended, proto.OutcomeUnknown)

	// A subagent's tool may finish after the main turn did.
	sub := f.ask(t, fromSubagent)
	f.allow(t, sub)
	f.post(`{"hook_event_name":"PermissionRequest"}`, "Stop")
	f.want(t, sub, proto.OutcomeUnknown)
	f.post(fromSubagent, "PostToolUse")
	f.want(t, sub, proto.OutcomeConfirmed)

	exited := f.ask(t, strings.Replace(write, `"a"`, `"c"`, 1))
	f.allow(t, exited)
	_ = f.terms.started[0].Close()
	eventually(t, "the exit", func() bool { return f.outcome(t, exited.id) == proto.OutcomeUnknown })
}

// PostToolUse does not say which of two identical calls it is of.
func TestIdenticalCallsAreNotGuessed(t *testing.T) {
	f := newCards(t, time.Minute)
	f.env(t)
	a, b := f.ask(t, write), f.ask(t, write)
	f.allow(t, b)
	f.post(write, "PostToolUse")
	f.want(t, a, proto.OutcomeUnknown)
	f.want(t, b, proto.OutcomeUnknown)
	if out := a.wait(t); out != "" {
		t.Fatalf("printed %q", out)
	}
	if r, err := f.Answer(proto.RequestAnswerParams{ID: a.id, Decision: proto.DecisionAllow}); err != nil || r.Outcome != proto.OutcomeUnknown {
		t.Fatal(r.Outcome, err)
	}

	// An answered one is no longer told apart once the same call is asked again.
	c := f.ask(t, strings.Replace(write, `"a"`, `"c"`, 1))
	f.allow(t, c)
	d := f.ask(t, strings.Replace(write, `"a"`, `"c"`, 1))
	f.want(t, c, proto.OutcomeUnknown)
	f.want(t, d, proto.OutcomeOpen)

	// The same call by another agent is told apart.
	main := f.ask(t, strings.Replace(fromSubagent, `"agent_id":"a1",`, "", 1))
	sub := f.ask(t, fromSubagent)
	f.post(fromSubagent, "PostToolUse")
	f.want(t, sub, proto.OutcomeAnsweredAtDesk)
	f.want(t, main, proto.OutcomeOpen)
}

func TestOneSessionCannotTakeEveryRequest(t *testing.T) {
	f := newCards(t, time.Minute)
	f.env(t)
	for i := range maxOpenSession {
		f.ask(t, strings.Replace(write, `"a"`, `"`+strings.Repeat("x", i+1)+`"`, 1))
	}
	// One more is not held.
	f.run(context.Background(), write, nil, true)
	if n := len(f.Requests()); n != maxOpenSession {
		t.Fatal(n)
	}
}
