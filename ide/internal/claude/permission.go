package claude

// Permission cards. The PermissionRequest hook stays connected while a device
// may answer. What Claude Code does around it was observed on Windows with
// 2.1.336 only (the replays in testdata):
//
//   - the dialog stays in the terminal while the hook waits;
//   - an approval at the desk does not stop the hook, so only PostToolUse says
//     it happened, and a later answer is ignored without any error;
//   - No or Esc at the desk kills the hook and sends no event, so the dropped
//     connection is the only sign;
//   - a force-killed claude can leave the hook running.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
)

// holdFor is how long a request waits for a device. The hook's own timeout in
// the settings is a little longer, so that the host gives up first.
const (
	holdFor    = 600 * time.Second
	holdMargin = 15 * time.Second
)

// cardsVersion is the Claude Code whose Allow and Deny were proven.
var cardsVersion = [3]int{2, 1, 336}

const (
	// maxInput is the largest tool input a card carries whole. A larger one is
	// cut, and can then only be refused: nobody should allow what they were
	// not shown.
	maxInput = 64 << 10
	maxOpen  = 32
	// maxOpenSession keeps one session from taking all of maxOpen.
	maxOpenSession = 8
	// maxClosed is how many answered or closed requests are kept. A window
	// keeps as many (settledKeptAll in web/src/sessions/requests.ts).
	maxClosed = 100
)

type request struct {
	proto.PendingRequest
	key   [sha256.Size]byte
	agent string          // the subagent that asked, or "" for the main one
	input json.RawMessage // whole, unless Truncated
	// reply wakes the held hook: the JSON to print, or nil to say nothing.
	reply chan []byte
	// done means no later event of Claude's is about this request.
	done bool
}

// offersCards reports whether sessions of this claude get cards: on Windows
// only, from cardsVersion.
func (m *Manager) offersCards() bool {
	return m.goos == "windows" && m.runsAtLeast(cardsVersion)
}

// requestKey identifies a call by tool and input: PermissionRequest has no
// tool_use_id. A question's PostToolUse adds the answers to the input, and a
// plan's has an empty input.
func requestKey(tool string, raw json.RawMessage) [sha256.Size]byte {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if tool == "ExitPlanMode" || d.Decode(&v) != nil {
		v = nil
	}
	if o, ok := v.(map[string]any); ok && tool == "AskUserQuestion" {
		delete(o, "answers")
		delete(o, "annotations")
	}
	b, _ := json.Marshal(v) // object keys come out sorted
	return sha256.Sum256(append([]byte(tool+"\x00"), b...))
}

func capValues(v any) any {
	switch x := v.(type) {
	case string:
		return api.Clip(x, maxString)
	case []any:
		for i := range x {
			x[i] = capValues(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = capValues(x[k])
		}
	}
	return v
}

// cardInput is the input as a card gets it.
func cardInput(raw json.RawMessage) (shown map[string]any, truncated bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&shown) != nil || shown == nil {
		return map[string]any{}, true
	}
	if len(raw) <= maxInput {
		return shown, false
	}
	capValues(shown)
	if b, err := json.Marshal(shown); err != nil || len(b) > maxInput {
		shown = map[string]any{}
	}
	return shown, true
}

func (m *Manager) requestChanged(r *request) { m.o.Broadcast("request.changed", r.PendingRequest) }

// release lets the held hook go without a decision, which leaves any dialog in
// the terminal as it is.
func (r *request) release() {
	select {
	case r.reply <- nil:
	default:
	}
}

// closeRequest ends an open request that no device answered. The caller holds m.mu.
func (m *Manager) closeRequest(r *request, outcome proto.Outcome) {
	if r.Outcome != proto.OutcomeOpen {
		return
	}
	r.Outcome = outcome
	r.release()
	m.requestChanged(r)
}

// closeRequests ends everything a session whose claude has gone was asking.
// The caller holds m.mu.
func (m *Manager) closeRequests(sessionID string, outcome proto.Outcome) {
	for _, r := range m.requests {
		if r.SessionID == sessionID {
			m.closeRequest(r, outcome)
			m.forget(r)
			r.done = true
		}
	}
}

// forget gives up on hearing what became of an answer that was sent. The caller
// holds m.mu.
func (m *Manager) forget(r *request) {
	if r.Outcome == proto.OutcomeSent {
		r.Outcome = proto.OutcomeUnknown
		m.requestChanged(r)
	}
}

func (m *Manager) openRequest(sessionID string) *request {
	for _, r := range m.requests {
		if r.SessionID == sessionID && r.Outcome == proto.OutcomeOpen {
			return r
		}
	}
	return nil
}

// settle takes what an event says about a session's requests. The caller holds
// m.mu.
func (m *Manager) settle(sessionID string, e Event) {
	switch e.Name {
	case "PostToolUse", "PostToolUseFailure":
		m.ran(sessionID, e)
	case "Stop", "StopFailure", "UserPromptSubmit":
		// An open request's hook is still connected, so it is still being asked:
		// a background subagent outlives the turn. Its answer is also left
		// open to a later PostToolUse.
		for _, r := range m.requests {
			if r.SessionID == sessionID && r.Outcome != proto.OutcomeOpen {
				m.forget(r)
				r.done = r.done || r.agent == ""
			}
		}
	case "SubagentStop":
		for _, r := range m.requests {
			if r.SessionID == sessionID && e.AgentID != "" && r.agent == e.AgentID && r.Outcome != proto.OutcomeOpen {
				m.forget(r)
				r.done = true
			}
		}
	}
}

// ran takes the end of a tool call. The caller holds m.mu.
func (m *Manager) ran(sessionID string, e Event) {
	key := requestKey(e.ToolName, e.rawInput)
	var matching []*request
	for _, r := range m.requests {
		if r.SessionID == sessionID && r.agent == e.AgentID && !r.done && r.key == key {
			matching = append(matching, r)
		}
	}
	if len(matching) == 0 {
		return
	}
	// Which of several identical calls it was is not said, so none is confirmed.
	if len(matching) > 1 {
		for _, r := range matching {
			m.closeRequest(r, proto.OutcomeUnknown)
			m.forget(r)
			r.done = true
		}
		return
	}
	r := matching[0]
	r.done = true
	switch r.Outcome {
	case proto.OutcomeOpen:
		m.closeRequest(r, proto.OutcomeAnsweredAtDesk)
		return
	case proto.OutcomeSent, proto.OutcomeUnknown:
		if e.Interrupted {
			m.forget(r)
			return
		}
		r.Outcome = proto.OutcomeConfirmed
	case proto.OutcomeDeniedSent:
		// The tool ran all the same: the desk was first.
		r.Outcome = proto.OutcomeUnused
	default:
		return
	}
	m.requestChanged(r)
}

// add records a request, forgetting the oldest closed ones. The caller holds
// m.mu.
func (m *Manager) add(r *request) {
	closed := 0
	for _, x := range m.requests {
		if x.Outcome != proto.OutcomeOpen {
			closed++
		}
	}
	m.requests = slices.DeleteFunc(m.requests, func(x *request) bool {
		if closed < maxClosed || x.Outcome == proto.OutcomeOpen {
			return false
		}
		closed--
		return true
	})
	m.requests = append(m.requests, r)
}

// open records the request of a PermissionRequest event, or nil when its
// session is not one that may be asked from a device.
func (m *Manager) open(sessionID, launchID string, e Event) *request {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.apply(sessionID, launchID, e)
	if s == nil || !s.cards {
		return nil
	}
	open, own := 0, 0
	for _, x := range m.requests {
		if x.Outcome == proto.OutcomeOpen {
			open++
			if x.SessionID == sessionID {
				own++
			}
		}
	}
	if open >= maxOpen || own >= maxOpenSession {
		return nil
	}
	shown, truncated := cardInput(e.rawInput)
	r := &request{
		PendingRequest: proto.PendingRequest{
			ID: id.New(16), SessionID: sessionID, Kind: waitKind(e.ToolName), ToolName: e.ToolName,
			ToolInput: shown, Truncated: truncated, OpenedAt: now(), Outcome: proto.OutcomeOpen,
		},
		key:   requestKey(e.ToolName, e.rawInput),
		agent: e.AgentID,
		reply: make(chan []byte, 1),
	}
	if !truncated {
		r.input = e.rawInput
	}
	// An identical earlier call can no longer be told from this one.
	for _, x := range m.requests {
		if x.SessionID == sessionID && x.agent == r.agent && x.key == r.key && x.Outcome != proto.OutcomeOpen {
			m.forget(x)
			x.done = true
		}
	}
	m.add(r)
	m.o.Broadcast("request.opened", r.PendingRequest)
	return r
}

// serveHeld keeps a PermissionRequest hook waiting until a device answers, the
// desk does, the time runs out or the hook goes away.
func (m *Manager) serveHeld(w http.ResponseWriter, req *http.Request, sessionID, launchID string, e Event) {
	r := m.open(sessionID, launchID, e)
	if r == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	timer := time.NewTimer(m.hold)
	defer timer.Stop()
	var reply []byte
	select {
	case reply = <-r.reply:
		if req.Context().Err() != nil && reply != nil {
			m.lost(r)
			return
		}
	case <-timer.C:
		m.mu.Lock()
		m.closeRequest(r, proto.OutcomeTimedOut)
		m.mu.Unlock()
		// An answer may have beaten the timer.
		select {
		case reply = <-r.reply:
		default:
		}
	case <-req.Context().Done():
		m.lost(r)
		return
	}
	if reply == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(reply)
}

// lost handles a hook that went away. While the request was open, that is what
// No or Esc at the desk does. Claude sends nothing more, so what the session is
// doing is unknown rather than still waiting.
func (m *Manager) lost(r *request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch r.Outcome {
	case proto.OutcomeSent, proto.OutcomeDeniedSent:
		// Answered, but there was no hook left to take it.
		if !r.done {
			r.Outcome, r.done = proto.OutcomeUnused, true
			m.requestChanged(r)
		}
		return
	case proto.OutcomeOpen:
	default:
		return
	}
	m.closeRequest(r, proto.OutcomeAnsweredAtDesk)
	r.done = true
	s, err := m.find(r.SessionID)
	if err != nil || s.State != proto.StateWaiting || m.openRequest(s.ID) != nil {
		return
	}
	s.setState(proto.StateUnknown)
	s.Tool = ""
	m.changed(s)
}

// Requests returns the open requests and the recently closed ones.
func (m *Manager) Requests() []proto.PendingRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]proto.PendingRequest, 0, len(m.requests))
	for _, r := range m.requests {
		out = append(out, r.PendingRequest)
	}
	return out
}

// Answer sends a device's decision to the waiting hook. An answer to a request
// that the desk or the clock closed is reported unused; the first answer from
// a device wins over a second.
func (m *Manager) Answer(p proto.RequestAnswerParams) (proto.PendingRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.requests, func(r *request) bool { return r.ID == p.ID })
	if i < 0 {
		return proto.PendingRequest{}, api.Errorf(proto.CodeNotFound, "that request is gone")
	}
	r := m.requests[i]
	switch r.Outcome {
	case proto.OutcomeOpen:
	case proto.OutcomeAnsweredAtDesk, proto.OutcomeExpired, proto.OutcomeTimedOut:
		r.Outcome = proto.OutcomeUnused
		m.requestChanged(r)
		return r.PendingRequest, nil
	case proto.OutcomeUnused, proto.OutcomeUnknown:
		return r.PendingRequest, nil
	default:
		return proto.PendingRequest{}, api.Errorf(proto.CodeConflict, "that request was already answered")
	}
	reply, outcome, err := r.decision(p)
	if err != nil {
		return proto.PendingRequest{}, err
	}
	r.Outcome = outcome
	r.reply <- reply // empty: only open requests are released or answered
	m.requestChanged(r)
	return r.PendingRequest, nil
}

// decision builds what the hook prints.
func (r *request) decision(p proto.RequestAnswerParams) ([]byte, proto.Outcome, error) {
	type decision struct {
		Behavior     string          `json:"behavior"`
		Message      string          `json:"message,omitempty"`
		UpdatedInput json.RawMessage `json:"updatedInput,omitempty"`
	}
	invalid := func(why string) ([]byte, proto.Outcome, error) {
		return nil, "", api.Errorf(proto.CodeInvalid, "%s", why)
	}
	deny := func(fallback string) decision {
		message := strings.TrimSpace(api.Clip(p.Reason, maxString))
		if message == "" {
			message = fallback
		}
		return decision{Behavior: "deny", Message: message}
	}
	var d decision
	outcome := proto.OutcomeSent
	switch p.Decision {
	case proto.DecisionDeny:
		d, outcome = deny("Denied from a paired device."), proto.OutcomeDeniedSent
	case proto.DecisionDismiss:
		if r.Kind != proto.WaitQuestion {
			return invalid("only a question can be dismissed")
		}
		d, outcome = deny("The user dismissed the question."), proto.OutcomeDeniedSent
	case proto.DecisionAllow, proto.DecisionChoice, proto.DecisionApprovePlan:
		want := map[proto.Decision]proto.WaitKind{
			proto.DecisionAllow:       proto.WaitPermission,
			proto.DecisionChoice:      proto.WaitQuestion,
			proto.DecisionApprovePlan: proto.WaitPlan,
		}[p.Decision]
		// A bare allow of a question or plan is ignored by Claude.
		if r.Kind != want {
			return invalid("that answer does not fit this request")
		}
		if r.Truncated {
			return invalid("this is too large to show here; answer it in the terminal")
		}
		d.Behavior = "allow"
		switch r.Kind {
		case proto.WaitPlan:
			d.UpdatedInput = r.input
		case proto.WaitQuestion:
			if len(p.Answers) > 0 {
				input, ok := answeredAll(r.input, p.Answers)
				if !ok {
					return invalid("answer every question with its choices, or answer in the terminal")
				}
				d.UpdatedInput = input
				break
			}
			choice := p.Choice
			if p.Typed {
				choice = ownAnswer(p.Choice)
				if choice == "" {
					return invalid("type an answer")
				}
			}
			input, ok := answered(r.input, choice, p.Typed)
			if !ok {
				return invalid("pick one of the choices, or answer in the terminal")
			}
			d.UpdatedInput = input
		}
	default:
		return invalid("unknown answer")
	}
	b, err := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PermissionRequest", "decision": d,
	}})
	return b, outcome, err
}

// ownAnswer is an answer typed on a device as Claude is given it: trimmed, at
// most maxString bytes, with no control character but new lines and tabs.
func ownAnswer(text string) string {
	text = strings.ToValidUTF8(text, "")
	text = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (r >= 0x20 && r != 0x7f && (r < 0x80 || r > 0x9f)) {
			return r
		}
		return -1
	}, text)
	return strings.TrimSpace(api.Clip(strings.TrimSpace(text), maxString))
}

// option is one of a question's choices, as far as answering it goes.
type option struct {
	Label string `json:"label"`
}

// answered is a question's input with the choice filled in: one of its
// labels, or with typed the person's own answer. Several questions and
// multi-select are answered in the terminal.
func answered(input json.RawMessage, choice string, typed bool) (json.RawMessage, bool) {
	var q struct {
		Questions []struct {
			Question    string   `json:"question"`
			MultiSelect bool     `json:"multiSelect"`
			Options     []option `json:"options"`
		} `json:"questions"`
	}
	var whole map[string]json.RawMessage
	if json.Unmarshal(input, &q) != nil || json.Unmarshal(input, &whole) != nil ||
		len(q.Questions) != 1 || q.Questions[0].MultiSelect {
		return nil, false
	}
	if !typed && !slices.Contains(q.Questions[0].Options, option{Label: choice}) {
		return nil, false
	}
	answers, err := json.Marshal(map[string]string{q.Questions[0].Question: choice})
	if err != nil {
		return nil, false
	}
	whole["answers"] = answers
	b, err := json.Marshal(whole)
	return b, err == nil
}

// multiSep joins a multi-select's labels in its answer, as Claude Code does.
const multiSep = ", "

// answeredAll is a question request's input with every question answered
// from answers, by its text. A single-select takes one of its labels or the
// person's own words; a multi-select one or more of its labels, joined by
// multiSep. A question left out, or a label it does not have, is refused.
func answeredAll(input json.RawMessage, answers map[string]string) (json.RawMessage, bool) {
	var q struct {
		Questions []struct {
			Question    string   `json:"question"`
			MultiSelect bool     `json:"multiSelect"`
			Options     []option `json:"options"`
		} `json:"questions"`
	}
	var whole map[string]json.RawMessage
	if json.Unmarshal(input, &q) != nil || json.Unmarshal(input, &whole) != nil || len(q.Questions) == 0 || len(answers) != len(q.Questions) {
		return nil, false
	}
	out := make(map[string]string, len(q.Questions))
	for _, x := range q.Questions {
		a, ok := answers[x.Question]
		if !ok {
			return nil, false
		}
		if x.MultiSelect {
			for _, label := range strings.Split(a, multiSep) {
				if !slices.Contains(x.Options, option{Label: label}) {
					return nil, false
				}
			}
		} else if a = ownAnswer(a); a == "" {
			return nil, false
		}
		out[x.Question] = a
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, false
	}
	whole["answers"] = b
	b, err = json.Marshal(whole)
	return b, err == nil
}

func registerRequests(srv *api.Server, m *Manager) {
	srv.Handle("requests.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.RequestList, error) {
		return proto.RequestList{Requests: m.Requests()}, nil
	}))
	srv.Handle("requests.answer", api.Func(func(_ context.Context, _ *api.Conn, p proto.RequestAnswerParams) (proto.PendingRequest, error) {
		return m.Answer(p)
	}))
}
