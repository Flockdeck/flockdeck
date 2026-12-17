package claude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// startAgainWait is how long StartAgain waits for a session it started to
// send its first hook before it starts the next. Each Claude takes memory as
// it starts, so a host with many sessions does not start them all at once.
const startAgainWait = 30 * time.Second

// endedWithHost is how long before the host stops a process may end and still
// count as ended by the stop. A sign-out or shutdown signals every program at
// once, so Claude can end a moment before the host hears of it.
const endedWithHost = 3 * time.Second

// Stop is called as the host stops, whatever stops it: a quit, a signal, a
// sign-out or shutdown, or a restart for an update. It may be called more than
// once. The sessions whose processes end then stay saved as running, and the
// next host starts them again, as it does after a crash. So does a session
// whose process ended within endedWithHost before the stop. Each call writes
// what is still to be written, so a change made between the first call and
// the last is kept.
func (m *Manager) Stop() {
	defer m.flush()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopping {
		return
	}
	m.stopping = true
	since := m.clock().Add(-endedWithHost)
	changed := false
	for _, s := range m.sessions {
		if s.State == proto.StateExited && !s.exitedAt.IsZero() && !s.exitedAt.Before(since) {
			s.resume, changed = true, true
		}
	}
	if changed {
		m.save()
	}
}

// StartAgain starts the sessions that were running when the last host
// stopped, each resuming its conversation, so that a helper comes back as it
// was and its parent can still message it. They start one at a time: the
// next once the last has sent its first hook, shows a question before it
// starts, or has ended, or after m.again. Without a Claude Code to run, or
// once the host is stopping, it starts no more, and those not started stay
// saved for the next host.
func (m *Manager) StartAgain(ctx context.Context) {
	defer guard.Recover("starting sessions again")
	ids := m.toStartAgain()
	for i, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if _, err := m.program(ctx); err != nil {
			if ctx.Err() == nil {
				m.o.Log.Printf("claude: not starting sessions again as the host started: %v", err)
				m.noteNotStarted(ids[i:], notStarted(reason(err)))
			}
			return
		}
		m.startOneAgain(ctx, func() (begun, ended <-chan struct{}, ok bool) { return m.startAgain(ctx, id) })
	}
}

// startOneAgain starts a session again with start, which says whether it did,
// and waits until it has begun or ended, or for m.again. Sessions are started
// again one at a time, those of StartAgain and those whose Claude Code ended
// unexpectedly alike: Claude Code takes its memory as it starts, so several
// that end together, as when the computer ran out of memory and ended them,
// would otherwise all start at once, each finding the memory the others are
// about to take still free.
func (m *Manager) startOneAgain(ctx context.Context, start func() (begun, ended <-chan struct{}, ok bool)) {
	m.startingAgain.Lock()
	defer m.startingAgain.Unlock()
	begun, ended, ok := start()
	if !ok {
		return
	}
	timer := time.NewTimer(m.again)
	defer timer.Stop()
	select {
	case <-begun:
	case <-ended:
	case <-timer.C:
	case <-ctx.Done():
	}
}

func (m *Manager) toStartAgain() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for _, s := range m.sessions {
		if s.resume {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

// startAgain starts one session again, and returns what closes once it has
// begun or ended. It is false for a session not started: one the user ended
// or started by hand meanwhile, one whose project or folder is gone, or one
// that failed to start. Those are not tried again by a later host.
func (m *Manager) startAgain(ctx context.Context, id string) (begun, ended <-chan struct{}, ok bool) {
	s, old, err := m.claim(id)
	if err != nil {
		return nil, nil, false // ended, or being restarted by hand
	}
	why := ""
	switch {
	case old != nil:
		// Started by hand meanwhile, so it runs already.
	case !m.projectOpen(s.ProjectID):
		why = "its project is closed"
	default:
		m.mu.Lock()
		if s.cut {
			s.launchNotice = cutNotice
		}
		m.mu.Unlock()
		if _, err := m.restart(ctx, s, nil, 0, 0, againStart); err != nil {
			m.mu.Lock()
			s.launchNotice = ""
			m.mu.Unlock()
			if ctx.Err() != nil {
				return nil, nil, false // the host is stopping; the next one tries
			}
			m.o.Log.Printf("claude: starting %s again as the host started: %v", s.Name, err)
			m.keepStopped(s, false, notStarted(reason(err)))
			return nil, nil, false
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		return s.begun, s.term.Done(), true
	}
	notice := ""
	if why != "" {
		m.o.Log.Printf("claude: not starting %s again as the host started: %s", s.Name, why)
		notice = notStarted(why)
	}
	m.keepStopped(s, true, notice)
	return nil, nil, false
}

// cutNotice is the notice of a session started again after the host
// stopped in the middle of its turn: Claude resumes the conversation, and
// waits to be told to go on.
const cutNotice = "Flockdeck restarted during this session's turn, so the turn stopped part way. Its conversation was resumed: tell it to carry on."

// movedNotice is the notice of a session moved to the provider named to in the
// middle of its turn.
func movedNotice(to string) string {
	return "This session moved to " + to + " during its turn, so the turn stopped part way. Its conversation was resumed: tell it to carry on."
}

// keepStopped saves s as not to be started again, with the notice that says
// why, and lets go of the claim on it when claimed.
func (m *Manager) keepStopped(s *session, claimed bool, notice string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.resume = false
	if claimed {
		s.busy = false
	}
	if notice != "" {
		s.Notice = notice
	}
	m.changed(s)
	m.save()
}

// noteNotStarted gives the sessions still to be started again a notice that
// says why they were not. They stay to be started by the next host.
func (m *Manager) noteNotStarted(ids []string, notice string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.resume && slices.Contains(ids, s.ID) {
			s.Notice = notice
			m.changed(s)
		}
	}
	m.save()
}

// notStarted is the notice of a session the host did not start again.
func notStarted(why string) string {
	return "Flockdeck did not start this session again: " + strings.TrimSuffix(why, ".") + "."
}

// reason is what an error says to the user.
func reason(err error) string {
	var coded *proto.Error
	if errors.As(err, &coded) {
		return coded.Message
	}
	return api.Plain(err)
}

func (m *Manager) projectOpen(id string) bool {
	_, err := m.o.Projects.Get(id)
	return err == nil
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// ForgetProject is told of a project that is gone for good: opening its
// folder again makes a new project. Its sessions with no process are taken
// off the list, and the others are no longer started again after a restart.
func (m *Manager) ForgetProject(projectID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions = slices.DeleteFunc(m.sessions, func(s *session) bool {
		if s.ProjectID != projectID {
			return false
		}
		s.resume, s.projectGone = false, true
		if s.busy || s.term != nil && s.State != proto.StateExited {
			return false
		}
		m.removeSettings(s.ID)
		return true
	})
	m.save()
}

// After Claude Code ends unexpectedly, the host starts the session again
// after reviveAfter, resuming its conversation, up to reviveLimit times within
// reviveWindow. One that keeps ending is left stopped, for the user to look.
const (
	reviveAfter  = 2 * time.Second
	reviveLimit  = 3
	reviveWindow = 10 * time.Minute
)

// revive starts s again after its process t ended with code, when that end
// was unexpected: Claude Code had begun and ended with an error, as a crash or
// a killed process does. One the user ends, by /exit, ends with 0, and one
// that ends before it begins could not start, which starting again would not
// mend. Until it starts, it is saved to start again, so that a host that stops
// meanwhile starts it. The caller holds m.mu.
func (m *Manager) revive(s *session, t Terminal, code int) {
	if code == 0 || !s.hasBegun() {
		return
	}
	now := m.clock()
	s.revived = slices.DeleteFunc(s.revived, func(at time.Time) bool { return now.Sub(at) > reviveWindow })
	if len(s.revived) >= reviveLimit {
		s.Notice = fmt.Sprintf("Claude Code ended unexpectedly %d times in %d minutes, with exit code %d, so Flockdeck left this session stopped. Its terminal shows what Claude Code said last. Resume starts it again.", reviveLimit+1, int(reviveWindow/time.Minute), code)
		return
	}
	s.revived = append(s.revived, now)
	s.resume = true
	time.AfterFunc(m.reviveAfter, func() {
		m.startOneAgain(context.Background(), func() (begun, ended <-chan struct{}, ok bool) {
			return m.startAfterEnd(s, t, code)
		})
	})
}

// startAfterEnd starts s again after its process t ended unexpectedly with
// code, as revive arranged, unless the host is stopping, the user restarted or
// ended it meanwhile, or the computer has no memory for it now. It gives what
// closes once it has begun or ended, and whether it started.
func (m *Manager) startAfterEnd(s *session, t Terminal, code int) (begun, ended <-chan struct{}, ok bool) {
	m.mu.Lock()
	if m.stopping || s.term != t || s.busy || !s.resume || !slices.Contains(m.sessions, s) {
		m.mu.Unlock()
		return nil, nil, false
	}
	s.busy = true
	m.mu.Unlock()
	if err := m.roomFor(); err != nil {
		m.o.Log.Printf("claude: not starting %s again after it ended: %v", s.Name, err)
		m.keepStopped(s, true, notStarted(reason(err)))
		return nil, nil, false
	}
	m.mu.Lock()
	// Set by the launch as it starts, so that an end right after it is not
	// followed by this notice. A launch that finds the conversation gone
	// says that instead.
	s.launchNotice = fmt.Sprintf("Claude Code ended unexpectedly, with exit code %d, so Flockdeck started it again, resuming its conversation.", code)
	m.mu.Unlock()
	if _, err := m.restart(context.Background(), s, nil, 0, 0, againStart); err != nil {
		m.mu.Lock()
		s.launchNotice = ""
		// The host stopped meanwhile, as at a quit or sign-out: the session
		// is still saved to start again, by the next host.
		stopping := m.stopping
		m.mu.Unlock()
		if !stopping {
			m.o.Log.Printf("claude: starting %s again after it ended: %v", s.Name, err)
			m.keepStopped(s, false, notStarted(reason(err)))
		}
		return nil, nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.begun, s.term.Done(), true
}

// hasBegun reports whether the launch has started, or is held at a question.
func (s *session) hasBegun() bool {
	if s.begun == nil {
		return false
	}
	select {
	case <-s.begun:
		return true
	default:
		return false
	}
}

// begin says the launch has started, or is held at a question. It closes
// begun once and keeps it, so that StartAgain, which reads it after the start,
// finds it closed.
func (s *session) begin() {
	if s.begun == nil {
		return
	}
	select {
	case <-s.begun:
	default:
		close(s.begun)
	}
}
