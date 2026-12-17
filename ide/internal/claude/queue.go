package claude

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// A session's queued prompt is typed into it, as a paste and then Enter, once
// Claude waits at its prompt: idle or finished, with no question open.

const (
	maxQueued = 16 << 10
	// typeAfter lets the prompt come back after the turn ends, so the text
	// lands in it and not in the last of the turn's output.
	typeAfter = 500 * time.Millisecond
)

// queueable is text as a paste may carry it: lines end in CR, which the
// prompt reads as a new line inside a paste, and no other control character
// is kept, so the text cannot end the paste or press a key.
func queueable(text string) string {
	text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return '\r'
		case r == '\t':
			return r
		case r < 0x20, r >= 0x7f && r <= 0x9f:
			return -1
		}
		return r
	}, text)
}

// Queue keeps text to type into the session once Claude waits at its prompt,
// in place of any queued before. Empty text takes the queued prompt away. The
// prompt is for the conversation the session holds now: it goes if the
// session starts another, by /clear or a restart that could not resume it.
// With was, the queued prompt the caller saw, a prompt queued or sent since
// is not replaced: the first device's change stands, and the second hears so.
func (m *Manager) Queue(id, text string, was *string) (proto.Session, error) {
	text = queueable(text)
	if len(text) > maxQueued || !utf8.ValidString(text) {
		return proto.Session{}, api.Errorf(proto.CodeInvalid, "a queued prompt is at most %d KB of text", maxQueued>>10)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil {
		return proto.Session{}, err
	}
	switch {
	case was == nil || *was == s.Queued:
	case s.Queued == "":
		return proto.Session{}, api.Errorf(proto.CodeConflict, "the prompt queued for %s was sent or taken away meanwhile, so yours was not queued: queue it again", s.Name)
	default:
		return proto.Session{}, api.Errorf(proto.CodeConflict, "the prompt queued for %s was changed on another device meanwhile, so yours was not queued: look at it, then queue again", s.Name)
	}
	if s.Queued != text {
		s.Queued, s.queuedIn = text, s.ConversationID
		m.save()
		m.changed(s)
	}
	return s.view(), nil
}

// atPrompt says Claude waits for the next prompt.
func (s *session) atPrompt() bool {
	return s.term != nil && !s.busy && (s.State == proto.StateIdle || s.State == proto.StateFinished)
}

// typeQueued types the queued prompt a moment after the session comes to its
// prompt, if it is still there then. The caller holds m.mu.
func (m *Manager) typeQueued(s *session) {
	// A move waiting for the turn goes first; the prompt is typed after it.
	if s.Queued == "" || s.typing || s.MovingTo != "" || !s.atPrompt() {
		return
	}
	s.typing = true
	launch, text := s.LaunchID, s.Queued
	time.AfterFunc(m.typeAfter, func() { m.typeNow(s, launch, text) })
}

func (m *Manager) typeNow(s *session, launch, text string) {
	m.mu.Lock()
	s.typing = false
	if !slices.Contains(m.sessions, s) || s.LaunchID != launch || s.Queued != text || !s.atPrompt() {
		// Changed in the meantime: what it is now decides.
		m.typeQueued(s)
		m.mu.Unlock()
		return
	}
	t := s.term
	s.Queued = ""
	m.save()
	m.changed(s)
	m.mu.Unlock()
	err := t.Input([]byte("\x1b[200~" + text + "\x1b[201~"))
	if err == nil {
		err = t.Input([]byte("\r"))
	}
	if err != nil {
		m.o.Log.Printf("claude: typing the queued prompt of %s: %v", s.ID, err)
	}
}

// queuedDropped is what a session says when it drops the prompt queued for a
// conversation it no longer holds, after /clear or a restart that could not
// resume it.
const queuedDropped = "The prompt queued for its earlier conversation was not sent."

// moveAfterTurn notes that the session with id moves to the provider with id
// to once its turn ends, when it is working or asking the user, and gives it
// then. It is false for a session between turns, which moves at once.
func (m *Manager) moveAfterTurn(id, to string) (proto.Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	// One on that provider already is left to MoveTo, which leaves it be.
	if err != nil || s.term == nil || s.busy || s.Provider == to || s.State != proto.StateWorking && s.State != proto.StateWaiting {
		return proto.Session{}, false
	}
	s.MovingTo = to
	m.save()
	m.changed(s)
	return s.view(), true
}

// moveQueued starts the move a session waits for once its turn has ended.
// A move refused then is said in its notice. The caller holds m.mu.
func (m *Manager) moveQueued(s *session) {
	if s.MovingTo == "" || s.moving || !s.atPrompt() {
		return
	}
	s.moving = true
	id, to := s.ID, s.MovingTo
	go func() {
		defer guard.Recover("moving a session once its turn ended")
		// A turn begun meanwhile is waited for again.
		_, err := m.MoveTo(context.Background(), proto.SessionMoveParams{ID: id, Provider: to, AfterTurn: true})
		m.mu.Lock()
		defer m.mu.Unlock()
		s.moving = false
		if err != nil && s.MovingTo == to {
			s.MovingTo = ""
			s.Notice = "It was not moved once its turn ended: " + reason(err)
			m.save()
			m.changed(s)
		}
	}()
}
