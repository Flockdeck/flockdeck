package claude

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The environment a session's hooks inherit.
const (
	envToken  = api.EnvHelperToken
	envLaunch = api.EnvLaunch
)

// HookPath is where the host serves the receiver.
const HookPath = "/hook"

const (
	maxPayload = 64 << 20
	maxString  = 4 << 10
	maxTouched = 500
)

// Event is what is read of a hook's payload.
type Event struct {
	Name           string `json:"hook_event_name"`
	SessionID      string `json:"session_id"`
	Source         string `json:"source"`
	Trigger        string `json:"trigger"`
	Prompt         string `json:"prompt"`
	ToolName       string `json:"tool_name"`
	ToolUseID      string `json:"tool_use_id"`
	PermissionMode string `json:"permission_mode"`
	ToolInput      input  `json:"tool_input"`
	Notification   string `json:"notification_type"`
	Interrupted    bool   `json:"is_interrupt"`
	AgentID        string `json:"agent_id"`
	LastMessage    string `json:"last_assistant_message"`
	// Error is what a StopFailure ended on, such as rate_limit.
	Error          string `json:"error"`
	ErrorDetails   string `json:"error_details"`
	BackgroundTask []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"background_tasks"`
	rawInput json.RawMessage // tool_input as sent, to match and show requests
}

// input is the part of a tool's input that is kept: the file it touched.
type input struct {
	FilePath     string `json:"file_path"`
	NotebookPath string `json:"notebook_path"`
}

// parse reads a payload and keeps only capped strings of it.
func parse(payload []byte) (Event, error) {
	var e Event
	if err := json.Unmarshal(payload, &e); err != nil {
		return e, err
	}
	var whole struct {
		ToolInput json.RawMessage `json:"tool_input"`
	}
	if err := json.Unmarshal(payload, &whole); err != nil {
		return e, err
	}
	e.rawInput = whole.ToolInput
	for _, s := range []*string{&e.Name, &e.SessionID, &e.Source, &e.Trigger, &e.Prompt, &e.ToolName,
		&e.ToolInput.FilePath, &e.ToolInput.NotebookPath, &e.Notification, &e.AgentID, &e.PermissionMode, &e.ToolUseID, &e.Error} {
		*s = api.Clip(*s, maxString)
	}
	return e, nil
}

func waitKind(tool string) proto.WaitKind {
	switch tool {
	case "AskUserQuestion":
		return proto.WaitQuestion
	case "ExitPlanMode":
		return proto.WaitPlan
	}
	return proto.WaitPermission
}

// Apply updates a session from a hook event of its launch. An event of an
// earlier launch, or of no session, is dropped.
func (m *Manager) Apply(sessionID, launchID string, e Event) {
	m.applyAndKeep(sessionID, launchID, e)
}

// applyAndKeep is apply, then gives the history the file an edit tool is
// about to change, or has changed. The hook waits for it, so the file is read
// before the tool writes it.
func (m *Manager) applyAndKeep(sessionID, launchID string, e Event) *session {
	m.mu.Lock()
	of := m.apply(sessionID, launchID, e)
	var edit fileEdit
	var sh shellCall
	if of != nil {
		edit, sh = editOf(of, e), shellOf(of, e)
	}
	m.mu.Unlock()
	if m.o.History == nil {
		return of
	}
	if edit.rel != "" {
		m.o.History.Record(edit.dir, edit.rel, edit.by)
	}
	switch {
	case sh.start:
		m.o.History.ShellStarted(sh.dir, sh.session, sh.id, sh.by)
	case sh.end:
		m.o.History.ShellEnded(sh.dir, sh.session, sh.id)
	}
	return of
}

// shellCall is the start or end of a session's Bash call.
type shellCall struct {
	start, end       bool
	dir, session, id string
	by               proto.HistoryAuthor
}

// shellOf says whether e starts or ends s's Bash call. A turn that stops
// ends every call of the session, as one interrupted reports no end.
func shellOf(s *session, e Event) shellCall {
	c := shellCall{dir: s.Checkout, session: s.ID, id: e.ToolUseID}
	switch {
	case e.Name == "PreToolUse" && e.ToolName == "Bash":
		c.start, c.by = true, proto.HistoryAuthor{Kind: proto.AuthorSession, Name: s.Name}
	case (e.Name == "PostToolUse" || e.Name == "PostToolUseFailure" || e.Name == "PermissionDenied") && e.ToolName == "Bash":
		c.end = true
	case e.Name == "Stop" || e.Name == "StopFailure" || e.Name == "SessionEnd":
		c.end, c.id = true, ""
	}
	return c
}

type fileEdit struct {
	dir, rel string
	by       proto.HistoryAuthor
}

// editOf is the file in s's checkout that e says an edit tool is about to
// change (by no one yet) or has changed (by s).
func editOf(s *session, e Event) fileEdit {
	if e.Name != "PreToolUse" && e.Name != "PostToolUse" {
		return fileEdit{}
	}
	switch e.ToolName {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
	default:
		return fileEdit{}
	}
	at := e.ToolInput.FilePath
	if at == "" {
		at = e.ToolInput.NotebookPath
	}
	rel, err := filepath.Rel(s.Checkout, at)
	if at == "" || err != nil || !filepath.IsLocal(rel) {
		return fileEdit{}
	}
	edit := fileEdit{dir: s.Checkout, rel: filepath.ToSlash(rel)}
	if e.Name == "PostToolUse" {
		edit.by = proto.HistoryAuthor{Kind: proto.AuthorSession, Name: s.Name}
	}
	return edit
}

// apply is Apply with m.mu held. It returns the session the event is of, or nil
// when it was dropped.
func (m *Manager) apply(sessionID, launchID string, e Event) *session {
	s, err := m.find(sessionID)
	if err != nil || launchID == "" || s.LaunchID != launchID || s.State == proto.StateExited {
		return nil
	}
	s.begin()
	m.settle(s.ID, e)
	before, prompted, said := s.view(), s.prompt != "" || len(s.images) > 0, s.said
	// Any event is a sign of life; the mark goes with it. The view changes, so
	// the devices hear of it below.
	s.alive(m.clock())
	// A subagent may run in a mode of its own.
	if e.AgentID == "" && slices.Contains(permissionModes, e.PermissionMode) {
		s.Mode = e.PermissionMode
	}
	// Whether Anthropic is known to have run out, which makes a rate limit
	// of a launch on an API key the sign-in's limit too.
	s.ranOut = m.o.Limits != nil && m.o.Limits.State().Limited
	if !s.follow(e) {
		return s
	}
	m.noteLimit(s, e)
	switch e.Name {
	case "UserPromptSubmit", "PermissionRequest", "PostToolUse", "PostToolUseFailure", "PermissionDenied", "Stop", "StopFailure":
		s.deskRan = false
	}
	// Another call may run while one still waits to be answered, unless the
	// screen showed the desk answered it.
	if r := m.openRequest(s.ID); r != nil && s.State != proto.StateWaiting && !s.deskRan {
		s.wait(r.Kind, r.ToolName)
	}
	// The spawn tool's call is still being asked about.
	if s.asking > 0 && s.State == proto.StateWorking {
		s.wait(proto.WaitSpawn, s.Tool)
	}
	after := s.view()
	// The mode too, which the next host starts the session again in.
	if after.ConversationID != before.ConversationID || after.Name != before.Name || after.Mode != before.Mode ||
		len(after.FilesTouched) != len(before.FilesTouched) || prompted && s.prompt == "" && s.images == nil ||
		said != s.said || after.Notice != before.Notice || after.State == proto.StateLimited && before.State != proto.StateLimited {
		m.save()
	}
	m.tell(s)
	if !same(before, after) {
		m.changed(s)
	}
	return s
}

func (s *session) wait(kind proto.WaitKind, tool string) {
	s.setState(proto.StateWaiting)
	s.WaitingFor, s.Tool = kind, tool
}

func (s *session) working(tool string) {
	s.setState(proto.StateWorking)
	s.Tool, s.stopped = tool, false
}

func (s *session) rest(state proto.SessionState) {
	s.setState(state)
	s.Tool = ""
}

// follow moves the session's state as a hook event says. It is false for an
// event that says nothing about it.
func (s *session) follow(e Event) bool {
	switch e.Name {
	case "SessionStart":
		// It also follows a compaction, which may be in the middle of a turn.
		// A session started again while it has run out is still out until
		// it is moved or a prompt is sent.
		switch {
		case e.Source == "compact":
		case s.Limit != nil:
			s.rest(proto.StateLimited)
		default:
			s.rest(proto.StateIdle)
		}
		if validID(e.SessionID) {
			s.ConversationID = e.SessionID
		}
	case "UserPromptSubmit":
		s.working("")
		s.final = ""
		s.prompt, s.images = "", nil
		s.said = true
		if !s.screenLost {
			s.Notice = ""
		}
		s.Limit = nil
		if !s.named && shorten(e.Prompt) != "" {
			s.Name, s.named = shorten(e.Prompt), true
		}
	case "PreToolUse":
		switch kind := waitKind(e.ToolName); kind {
		case proto.WaitPermission:
			s.working(e.ToolName)
		default:
			s.wait(kind, e.ToolName)
		}
	case "PermissionRequest":
		s.wait(waitKind(e.ToolName), e.ToolName)
	case "Notification":
		// Only confirms a wait; idle_prompt changes nothing.
		if e.Notification == "permission_prompt" && s.State != proto.StateWaiting {
			s.wait(waitKind(s.Tool), s.Tool)
		}
	case "PostToolUse":
		s.working("")
		switch e.ToolName {
		case "Edit", "Write", "MultiEdit", "NotebookEdit":
			// alive marked the event's time.
			s.touch(e.ToolInput.FilePath, s.lastSign)
			s.touch(e.ToolInput.NotebookPath, s.lastSign)
		}
	case "PostToolUseFailure":
		if e.Interrupted {
			s.rest(proto.StateIdle)
		} else {
			s.working("")
		}
	case "PermissionDenied":
		s.working("")
	case "Stop", "StopFailure":
		s.stopped = true
		if e.LastMessage != "" {
			s.final = e.LastMessage
		}
		s.stopBackground(e)
		if reason := s.limitOf(e); reason != "" {
			// What a session on another provider runs into is that
			// server's, and Continue locally would not help.
			s.rest(proto.StateLimited)
			s.Limit = &proto.SessionLimit{Reason: reason}
			s.cleared = false
		} else {
			// Without a notice, a turn that failed read as one that finished.
			if e.Name == "StopFailure" && !s.screenLost {
				s.Notice = failedTurnNotice(e, provider.IsDefaultID(s.Provider))
			}
			if s.Background == 0 {
				s.rest(proto.StateFinished)
			} else {
				s.rest(proto.StateIdle)
			}
		}
	case "SubagentStart", "SubagentStop":
		s.subagent(e)
		// The last piece of background work of a finished turn.
		if s.stopped && s.State == proto.StateIdle && s.Background == 0 {
			s.rest(proto.StateFinished)
		}
	case "PreCompact":
		if e.Trigger == "manual" {
			s.working("")
		}
	case "PostCompact":
		if e.Trigger == "manual" {
			s.rest(proto.StateIdle)
		}
	default:
		// SessionEnd among them: only the process exiting means exited.
		return false
	}
	return true
}

// limitOf is the limit a StopFailure of a session on Anthropic ended on, or
// "" for another failure. Claude Code names the error
// (code.claude.com/docs/en/hooks, StopFailure): rate_limit covers rate and
// usage limits, billing_error the account's credit. A launch on an API key
// has no usage limit to wait out, so its rate_limit is a 429 that passes in
// moments, unless the status line has shown a window at 100%: only a
// subscription reports windows.
func (s *session) limitOf(e Event) proto.LimitReason {
	if e.Name != "StopFailure" || !provider.IsDefaultID(s.Provider) {
		return ""
	}
	switch {
	case e.Error == "rate_limit" && (!s.keyed || s.ranOut):
		return proto.LimitRate
	case e.Error == "billing_error":
		return proto.LimitBilling
	}
	return ""
}

// noteLimit tells the limits what a turn on Anthropic ended on, and gives a
// session that ran out the reset time when it is known. The limits are the
// subscription's: a launch on an API key, as a project's keys may give,
// neither sets nor clears them. Its rate limit, counted only once a window
// is full, resets when the window does; its credit has no reset time. The
// caller holds m.mu.
func (m *Manager) noteLimit(s *session, e Event) {
	if m.o.Limits == nil || !provider.IsDefaultID(s.Provider) {
		return
	}
	switch {
	case s.State == proto.StateLimited && s.limitOf(e) != "":
		if !s.keyed {
			m.o.Limits.Hit(s.Limit.Reason)
		}
		if !s.keyed || s.Limit.Reason == proto.LimitRate {
			s.Limit.ResetsAt = m.o.Limits.State().ResetsAt
		}
	case e.Name == "Stop" && !s.keyed:
		m.o.Limits.Clear()
	}
}

func same(a, b proto.Session) bool {
	return a.State == b.State && a.WaitingFor == b.WaitingFor && a.Tool == b.Tool && a.Name == b.Name &&
		a.Background == b.Background && a.ConversationID == b.ConversationID &&
		len(a.FilesTouched) == len(b.FilesTouched) && slices.Equal(a.Writes, b.Writes) && a.Notice == b.Notice && a.Limit == b.Limit && a.MovedFrom == b.MovedFrom &&
		a.StuckSince == b.StuckSince && a.StuckLong == b.StuckLong
}

// touch records a file a tool changed at now, relative to the checkout
// when inside: once in FilesTouched, and first in Writes, with the time.
func (s *session) touch(path string, now time.Time) {
	if path == "" {
		return
	}
	if rel, err := filepath.Rel(s.Checkout, path); err == nil && filepath.IsLocal(rel) {
		path = rel
	}
	path = filepath.ToSlash(path)
	if len(s.FilesTouched) < maxTouched && !slices.Contains(s.FilesTouched, path) {
		s.FilesTouched = append(s.FilesTouched, path)
	}
	writes := slices.DeleteFunc(slices.Clone(s.Writes), func(w proto.FileWrite) bool { return w.Path == path })
	s.Writes = append([]proto.FileWrite{{Path: path, At: now.UTC().Format(time.RFC3339)}}, writes[:min(len(writes), proto.MaxWrites-1)]...)
}

// ServeHTTP receives events posted by `flockdeck hook`.
func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !api.HasBearer(r, m.hookToken) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPayload))
	if err != nil {
		http.Error(w, "too large", http.StatusRequestEntityTooLarge)
		return
	}
	e, err := parse(body)
	if err != nil {
		http.Error(w, "bad payload", http.StatusBadRequest)
		return
	}
	session, launchID := r.URL.Query().Get("session"), r.Header.Get(api.LaunchHeader)
	if r.URL.Query().Get("hold") == "1" && e.Name == "PermissionRequest" {
		m.serveHeld(w, r, session, launchID, e)
		return
	}
	of := m.applyAndKeep(session, launchID, e)
	// A turn starts with what helpers answered while nobody was waiting.
	if of != nil && e.Name == "UserPromptSubmit" && m.o.Team != nil {
		if text := m.o.Team.Handover(session); text != "" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"hookSpecificOutput": map[string]any{
				"hookEventName": "UserPromptSubmit", "additionalContext": text,
			}})
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// RunHook is the `flockdeck hook` command: it hands the event on stdin to the
// host. It always succeeds, and says nothing unless a device answered a held
// permission request or helpers' answers wait for a prompt, so that Claude is
// never blocked by a host that has gone.
func RunHook(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) {
	var payload []byte
	if stdin != nil {
		// Read even when nothing will be sent, so claude's write is not cut.
		payload, _ = io.ReadAll(io.LimitReader(stdin, maxPayload))
	}
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	endpoint := fs.String("endpoint", "", "")
	id := fs.String("session", "", "")
	hold := fs.Bool("hold", false, "")
	if fs.Parse(args) != nil {
		return
	}
	host, ok := api.ToHost(*endpoint, *id)
	if !ok || !host.HasToken() {
		return
	}
	limit, query := 3*time.Second, ""
	if *hold {
		limit, query = holdFor+holdMargin, "&hold=1"
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	res, err := host.Post(ctx, query, payload)
	if err != nil {
		return
	}
	defer res.Body.Close()
	// The host answers 200 only when there is something to print.
	if res.StatusCode != http.StatusOK {
		return
	}
	// Whole or not at all.
	if reply, err := io.ReadAll(io.LimitReader(res.Body, 1<<20)); err == nil && json.Valid(reply) {
		_, _ = stdout.Write(reply)
	}
}
