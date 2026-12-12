package claude

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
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
// whose process ended within endedWithHost before the stop.
func (m *Manager) Stop() {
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
		begun, ended, ok := m.startAgain(ctx, id)
		if !ok {
			continue
		}
		timer := time.NewTimer(m.again)
		select {
		case <-begun:
		case <-ended:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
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
	case !isDir(s.Checkout):
		why = "its folder is gone"
	default:
		if _, err := m.restart(ctx, s, nil, 0, 0); err != nil {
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
		m.changed(s)
	}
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
	return err.Error()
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
