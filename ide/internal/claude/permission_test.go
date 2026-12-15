package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// cardsFixture is a Windows host whose claude is new enough for cards, with its
// hook receiver listening and one session.
type cardsFixture struct {
	*fixture
	url string
	s   proto.Session
}

func newCards(t *testing.T, hold time.Duration) *cardsFixture {
	t.Helper()
	f := newFixture(t)
	f.goos, f.hold = "windows", hold
	srv := httptest.NewServer(f.Manager)
	t.Cleanup(srv.Close)
	s := f.start(t, proto.SessionStartParams{})
	t.Cleanup(func() { _ = f.End(s.ID) })
	return &cardsFixture{f, srv.URL, s}
}

type heldHook struct {
	out  bytes.Buffer
	done chan struct{}
	kill context.CancelFunc
	id   string // of its request
}

func (f *cardsFixture) run(ctx context.Context, payload string, out *bytes.Buffer, hold bool) {
	args := []string{"--endpoint", f.url, "--session", f.s.ID}
	if hold {
		args = append(args, "--hold")
	}
	RunHook(ctx, args, strings.NewReader(payload), out)
}

func (f *cardsFixture) env(t *testing.T) {
	t.Setenv(envToken, f.hookToken)
	t.Setenv(envLaunch, f.get(t, f.s.ID).LaunchID)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// ask starts a held hook and waits for its request.
func (f *cardsFixture) ask(t *testing.T, payload string) *heldHook {
	t.Helper()
	have := len(f.Requests())
	ctx, kill := context.WithCancel(context.Background())
	h := &heldHook{done: make(chan struct{}), kill: kill}
	t.Cleanup(kill)
	go func() {
		defer close(h.done)
		f.run(ctx, payload, &h.out, true)
	}()
	eventually(t, "the request", func() bool { return len(f.Requests()) > have })
	h.id = f.Requests()[have].ID
	return h
}

func (h *heldHook) wait(t *testing.T) string {
	t.Helper()
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the hook is still held")
	}
	return h.out.String()
}

func (f *cardsFixture) outcome(t *testing.T, id string) proto.Outcome {
	t.Helper()
	for _, r := range f.Requests() {
		if r.ID == id {
			return r.Outcome
		}
	}
	t.Fatalf("no request %s", id)
	return ""
}

type recorded struct {
	Behavior     string         `json:"behavior"`
	Message      string         `json:"message"`
	UpdatedInput map[string]any `json:"updatedInput"`
}

// params is the device's answer that stands for what the spike's script wrote.
func params(r proto.PendingRequest, d recorded) proto.RequestAnswerParams {
	p := proto.RequestAnswerParams{ID: r.ID, Decision: proto.DecisionAllow, Reason: d.Message}
	switch {
	case d.Behavior == "deny":
		p.Decision = proto.DecisionDeny
	case r.Kind == proto.WaitPlan:
		p.Decision = proto.DecisionApprovePlan
	case r.Kind == proto.WaitQuestion:
		p.Decision = proto.DecisionChoice
		for _, v := range d.UpdatedInput["answers"].(map[string]any) {
			p.Choice = v.(string)
		}
	}
	return p
}

func TestReplayedSpikeLogs(t *testing.T) {
	const (
		confirmed = proto.OutcomeConfirmed
		denied    = proto.OutcomeDeniedSent
		desk      = proto.OutcomeAnsweredAtDesk
		unused    = proto.OutcomeUnused
	)
	for _, c := range []struct {
		name  string
		want  []proto.Outcome // of each request at the end
		state proto.SessionState
	}{
		{"allow", []proto.Outcome{confirmed}, proto.StateFinished},
		{"deny", []proto.Outcome{denied}, proto.StateFinished},
		{"terminal_allow", []proto.Outcome{unused}, proto.StateFinished}, // desk first, then a late deny
		{"terminal_no", []proto.Outcome{unused}, proto.StateUnknown},     // No or Esc, then a late allow
		{"timeout", []proto.Outcome{unused}, proto.StateFinished},
		{"two", []proto.Outcome{confirmed, denied}, proto.StateFinished},
		{"tworead", []proto.Outcome{desk, confirmed}, proto.StateFinished},
		{"ask", []proto.Outcome{confirmed}, proto.StateFinished},
		// The spike's bare allow of a question was ignored, so the host does
		// not send one.
		{"askdeny", []proto.Outcome{proto.OutcomeOpen}, proto.StateWaiting},
		{"questiondeny", []proto.Outcome{denied}, proto.StateFinished},
		{"planallow", []proto.Outcome{confirmed, confirmed}, proto.StateFinished},
		{"plandeny", []proto.Outcome{denied}, proto.StateFinished},
	} {
		t.Run(c.name, func(t *testing.T) {
			hold := time.Minute
			if c.name == "timeout" {
				hold = 300 * time.Millisecond
			}
			f := newCards(t, hold)
			f.env(t)
			file, err := os.Open("testdata/spike/" + c.name + ".jsonl")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			var hooks []*heldHook
			lines := bufio.NewScanner(file)
			for lines.Scan() {
				var step struct {
					Hook     json.RawMessage
					Answer   *int
					Gone     *int
					Expire   *int
					Decision json.RawMessage
				}
				if err := json.Unmarshal(lines.Bytes(), &step); err != nil {
					t.Fatal(err)
				}
				switch {
				case step.Hook != nil:
					if bytes.Contains(step.Hook, []byte(`"hook_event_name": "PermissionRequest"`)) {
						hooks = append(hooks, f.ask(t, string(step.Hook)))
						if got := f.get(t, f.s.ID); got.State != proto.StateWaiting {
							t.Fatalf("asking, the session is %s", got.State)
						}
						continue
					}
					f.run(context.Background(), string(step.Hook), nil, false)
				case step.Answer != nil:
					h := hooks[*step.Answer]
					var d recorded
					if err := json.Unmarshal(step.Decision, &d); err != nil {
						t.Fatal(err)
					}
					i := slices.IndexFunc(f.Requests(), func(r proto.PendingRequest) bool { return r.ID == h.id })
					r := f.Requests()[i]
					if r.Kind == proto.WaitQuestion && d.Behavior == "allow" && d.UpdatedInput == nil {
						if _, err := f.Answer(proto.RequestAnswerParams{ID: r.ID, Decision: proto.DecisionAllow}); err == nil {
							t.Fatal("a bare allow of a question was accepted")
						}
						continue
					}
					open := r.Outcome == proto.OutcomeOpen
					got, err := f.Answer(params(r, d))
					if err != nil {
						t.Fatal(err)
					}
					if !open {
						if got.Outcome != unused {
							t.Fatalf("a late answer is %s", got.Outcome)
						}
						continue
					}
					if got.Outcome == confirmed {
						t.Fatal("confirmed before Claude said so")
					}
					// What is printed is what the spike proved Claude takes.
					var printed, want any
					if err := json.Unmarshal([]byte(h.wait(t)), &printed); err != nil {
						t.Fatal(err)
					}
					_ = json.Unmarshal([]byte(`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":`+string(step.Decision)+`}}`), &want)
					if !reflect.DeepEqual(printed, want) {
						t.Fatalf("printed %v\nwant %v", printed, want)
					}
				case step.Gone != nil:
					h := hooks[*step.Gone]
					h.kill()
					eventually(t, "the drop to be seen", func() bool { return f.outcome(t, h.id) == desk })
					if got := f.get(t, f.s.ID); got.State != proto.StateUnknown {
						t.Fatalf("after No or Esc the session is %s", got.State)
					}
				case step.Expire != nil:
					h := hooks[*step.Expire]
					if out := h.wait(t); out != "" {
						t.Fatalf("an expired hook printed %q", out)
					}
					if got := f.outcome(t, h.id); got != proto.OutcomeTimedOut {
						t.Fatalf("timed out is %s", got)
					}
				}
			}
			if len(hooks) != len(c.want) {
				t.Fatalf("%d requests, want %d", len(hooks), len(c.want))
			}
			for i, h := range hooks {
				if got := f.outcome(t, h.id); got != c.want[i] {
					t.Errorf("request %d is %s, want %s", i, got, c.want[i])
				}
				if c.want[i] != proto.OutcomeOpen {
					h.wait(t) // no hook is left behind
				}
			}
			if got := f.get(t, f.s.ID).State; got != c.state {
				t.Errorf("session is %s, want %s", got, c.state)
			}
		})
	}
}

const write = `{"hook_event_name":"PermissionRequest","tool_name":"Write","tool_input":{"file_path":"a","content":"ok"}}`

// Two requests at once are answered on their own, and the session waits until
// neither is open.
func TestTwoAtOnce(t *testing.T) {
	f := newCards(t, time.Minute)
	f.env(t)
	a := f.ask(t, write)
	b := f.ask(t, strings.Replace(write, `"a"`, `"b"`, 1))
	if _, err := f.Answer(proto.RequestAnswerParams{ID: b.id, Decision: proto.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Answer(proto.RequestAnswerParams{ID: b.id, Decision: proto.DecisionDeny}); err == nil {
		t.Fatal("a second answer was taken")
	}
	f.run(context.Background(), strings.Replace(strings.Replace(write, "PermissionRequest", "PostToolUse", 1), `"a"`, `"b"`, 1), nil, false)
	if f.outcome(t, b.id) != proto.OutcomeConfirmed || f.outcome(t, a.id) != proto.OutcomeOpen {
		t.Fatalf("%+v", f.Requests())
	}
	if got := f.get(t, f.s.ID); got.State != proto.StateWaiting || got.Tool != "Write" {
		t.Fatalf("%+v", got)
	}
	// One rejected at the desk while another is open leaves it waiting.
	c := f.ask(t, strings.Replace(write, `"a"`, `"c"`, 1))
	c.kill()
	eventually(t, "the drop", func() bool { return f.outcome(t, c.id) == proto.OutcomeAnsweredAtDesk })
	if got := f.get(t, f.s.ID).State; got != proto.StateWaiting {
		t.Fatalf("session is %s", got)
	}
}

// A claude that is killed or ended can leave the hook running; the host lets it
// go.
func TestExitReleasesHeldHooks(t *testing.T) {
	f := newCards(t, time.Minute)
	f.env(t)
	h := f.ask(t, write)
	_ = f.terms.started[0].Close()
	if out := h.wait(t); out != "" {
		t.Fatalf("printed %q", out)
	}
	if got := f.outcome(t, h.id); got != proto.OutcomeExpired {
		t.Fatalf("outcome %s", got)
	}
}

// A restart or a move to another provider ends the process first. When the
// new one then fails to start, what the ended one was asking is over too,
// and is not left open to be answered for a process that is gone.
func TestAFailedRestartClosesTheEndedProcesssRequests(t *testing.T) {
	f := newCards(t, time.Minute)
	f.env(t)
	h := f.ask(t, write)
	f.terms.fail = errors.New("no terminal")
	if _, err := f.Restart(context.Background(), f.s.ID); err == nil {
		t.Fatal("the restart started with no terminal to start in")
	}
	if out := h.wait(t); out != "" {
		t.Fatalf("printed %q", out)
	}
	if got := f.outcome(t, h.id); got != proto.OutcomeExpired {
		t.Fatalf("the ended process's request is %s, want expired", got)
	}
}

func TestATooLargeInputCanOnlyBeRefused(t *testing.T) {
	f := newCards(t, time.Minute)
	f.env(t)
	h := f.ask(t, strings.Replace(write, `"ok"`, `"`+strings.Repeat("x", maxInput)+`"`, 1))
	r := f.Requests()[0]
	if !r.Truncated || len(r.ToolInput["content"].(string)) != maxString {
		t.Fatalf("truncated %v", r.Truncated)
	}
	if _, err := f.Answer(proto.RequestAnswerParams{ID: h.id, Decision: proto.DecisionAllow}); err == nil {
		t.Fatal("allowed what was not shown")
	}
	if _, err := f.Answer(proto.RequestAnswerParams{ID: h.id, Decision: proto.DecisionDeny}); err != nil {
		t.Fatal(err)
	}
	if out := h.wait(t); !strings.Contains(out, `"deny"`) {
		t.Fatalf("printed %q", out)
	}
}

// Cards are for Windows and a proven claude only; elsewhere the hook is the
// short one and nothing is held.
func TestWhereCardsAreOffered(t *testing.T) {
	for _, c := range []struct {
		goos, version string
		want          bool
	}{
		{"windows", "2.1.336 (Claude Code)", true},
		{"windows", "2.1.335 (Claude Code)", false},
		{"linux", "2.1.400 (Claude Code)", false},
		{"darwin", "2.1.400 (Claude Code)", false},
	} {
		f := newFixture(t)
		f.goos, f.version.version = c.goos, c.version
		s := f.start(t, proto.SessionStartParams{})
		b, err := os.ReadFile(f.settingsPath(s.ID))
		if err != nil {
			t.Fatal(err)
		}
		var settings struct {
			Hooks map[string][]struct {
				Hooks []struct {
					Args    []string
					Timeout int
				}
			}
		}
		if err := json.Unmarshal(b, &settings); err != nil {
			t.Fatal(err)
		}
		for event, m := range settings.Hooks {
			h := m[0].Hooks[0]
			held := c.want && event == "PermissionRequest"
			if slices.Contains(h.Args, "--hold") != held || (h.Timeout == 615) != held {
				t.Errorf("%s %s: %s hook is %+v", c.goos, c.version, event, h)
			}
		}
		// Even a hook that asks to be held is not, where cards are off.
		if !c.want {
			srv := httptest.NewServer(f.Manager)
			g := &cardsFixture{f, srv.URL, s}
			g.env(t)
			var out bytes.Buffer
			g.run(context.Background(), write, &out, true)
			srv.Close()
			if out.Len() != 0 || len(f.Requests()) != 0 || f.get(t, s.ID).State != proto.StateWaiting {
				t.Errorf("%s %s held a request", c.goos, c.version)
			}
		}
	}
}

// A device's answer must fit the request: Allow only a permission, a choice
// only a question with that choice, Approve plan only a plan, and Dismiss only
// a question. Anything else is refused, not sent to Claude as something it
// would read another way.
func TestAnAnswerThatDoesNotFitIsRefused(t *testing.T) {
	question := json.RawMessage(`{"questions":[{"question":"Which?","options":[{"label":"red"},{"label":"blue"}]}]}`)
	multi := json.RawMessage(`{"questions":[{"question":"Which?","multiSelect":true,"options":[{"label":"red"}]}]}`)
	req := func(kind proto.WaitKind, input json.RawMessage) *request {
		r := &request{input: input}
		r.Kind = kind
		return r
	}
	for name, c := range map[string]struct {
		r *request
		p proto.RequestAnswerParams
	}{
		"allow a question":      {req(proto.WaitQuestion, question), proto.RequestAnswerParams{Decision: proto.DecisionAllow}},
		"allow a plan":          {req(proto.WaitPlan, nil), proto.RequestAnswerParams{Decision: proto.DecisionAllow}},
		"choose on a permit":    {req(proto.WaitPermission, nil), proto.RequestAnswerParams{Decision: proto.DecisionChoice, Choice: "red"}},
		"approve a permit":      {req(proto.WaitPermission, nil), proto.RequestAnswerParams{Decision: proto.DecisionApprovePlan}},
		"dismiss a permit":      {req(proto.WaitPermission, nil), proto.RequestAnswerParams{Decision: proto.DecisionDismiss}},
		"dismiss a plan":        {req(proto.WaitPlan, nil), proto.RequestAnswerParams{Decision: proto.DecisionDismiss}},
		"a choice not offered":  {req(proto.WaitQuestion, question), proto.RequestAnswerParams{Decision: proto.DecisionChoice, Choice: "green"}},
		"multi-select":          {req(proto.WaitQuestion, multi), proto.RequestAnswerParams{Decision: proto.DecisionChoice, Choice: "red"}},
		"typed on multi-select": {req(proto.WaitQuestion, multi), proto.RequestAnswerParams{Decision: proto.DecisionChoice, Choice: "teal", Typed: true}},
		"typed nothing":         {req(proto.WaitQuestion, question), proto.RequestAnswerParams{Decision: proto.DecisionChoice, Choice: " \x07\n", Typed: true}},
		"unknown decision":      {req(proto.WaitPermission, nil), proto.RequestAnswerParams{Decision: "maybe"}},
	} {
		if b, _, err := c.r.decision(c.p); apitest.CodeOf(err) != proto.CodeInvalid || b != nil {
			t.Errorf("%s: %s, %v", name, b, err)
		}
	}
	// What fits is answered: a choice fills in the answer, Dismiss denies.
	b, outcome, err := req(proto.WaitQuestion, question).decision(proto.RequestAnswerParams{Decision: proto.DecisionChoice, Choice: "blue"})
	if err != nil || outcome != proto.OutcomeSent || !strings.Contains(string(b), `"answers":{"Which?":"blue"}`) || !strings.Contains(string(b), `"behavior":"allow"`) {
		t.Errorf("a choice: %s, %s, %v", b, outcome, err)
	}
	b, outcome, err = req(proto.WaitQuestion, question).decision(proto.RequestAnswerParams{Decision: proto.DecisionDismiss})
	if err != nil || outcome != proto.OutcomeDeniedSent || !strings.Contains(string(b), `"behavior":"deny"`) {
		t.Errorf("dismiss: %s, %s, %v", b, outcome, err)
	}
}

// Several questions, and multi-select, are answered from a device at once:
// every question by its text, a multi-select's labels joined as Claude Code
// joins them, a single-select's own words cleaned as a typed answer is. One
// left out, or a label not offered, is refused.
func TestEveryQuestionIsAnsweredAtOnce(t *testing.T) {
	input := json.RawMessage(`{"questions":[{"question":"Which colour?","options":[{"label":"red"},{"label":"blue"}]},{"question":"Which sizes?","multiSelect":true,"options":[{"label":"S"},{"label":"M"},{"label":"L"}]}]}`)
	ask := func(answers map[string]string) ([]byte, proto.Outcome, error) {
		r := &request{input: input}
		r.Kind = proto.WaitQuestion
		return r.decision(proto.RequestAnswerParams{Decision: proto.DecisionChoice, Answers: answers})
	}
	b, outcome, err := ask(map[string]string{"Which colour?": " teal\x1b ", "Which sizes?": "S, L"})
	if err != nil || outcome != proto.OutcomeSent || !strings.Contains(string(b), `"answers":{"Which colour?":"teal","Which sizes?":"S, L"}`) {
		t.Errorf("both: %s, %s, %v", b, outcome, err)
	}
	for name, answers := range map[string]map[string]string{
		"one left out":       {"Which colour?": "red"},
		"a size not offered": {"Which colour?": "red", "Which sizes?": "S, XL"},
		"no sizes":           {"Which colour?": "red", "Which sizes?": ""},
		"a colour of blanks": {"Which colour?": " \n", "Which sizes?": "M"},
		"another question":   {"Which colour?": "red", "Which shape?": "M"},
	} {
		if b, _, err := ask(answers); apitest.CodeOf(err) != proto.CodeInvalid || b != nil {
			t.Errorf("%s: %s, %v", name, b, err)
		}
	}
}

// An answer typed on a device reaches Claude as the question's Other does in
// the terminal: as the answer, whatever the choices, with no control
// character that could reach the terminal, and no longer than other text.
func TestATypedAnswerIsTheAnswer(t *testing.T) {
	question := json.RawMessage(`{"questions":[{"question":"Which?","options":[{"label":"red"},{"label":"blue"}]}]}`)
	r := &request{input: question}
	r.Kind = proto.WaitQuestion
	b, outcome, err := r.decision(proto.RequestAnswerParams{Decision: proto.DecisionChoice, Choice: "  teal,\x1b[2J please\n ", Typed: true})
	if err != nil || outcome != proto.OutcomeSent || !strings.Contains(string(b), `"answers":{"Which?":"teal,[2J please"}`) {
		t.Errorf("typed: %s, %s, %v", b, outcome, err)
	}
	if got := ownAnswer(strings.Repeat("é", maxString)); len(got) > maxString || !utf8.ValidString(got) {
		t.Errorf("a long answer is clipped whole: %d bytes", len(got))
	}
	if got := ownAnswer("one\ntwo\tthree\u0085"); got != "one\ntwo\tthree" {
		t.Errorf("kept %q", got)
	}
}
