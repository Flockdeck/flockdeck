package claude

import (
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Claude may ask something in its pane before it starts, whether a folder is
// trusted say, and sends no hook until it has been answered: SessionStart
// comes after. A launch still starting after startupFor is marked as waiting
// on a startup prompt, so that the user, and the parent of a helper, know to
// look at its pane.
const startupFor = 20 * time.Second

// watchStartup marks a launch that has sent no hook by m.startup.
func (m *Manager) watchStartup(s *session, launchID string, t Terminal) {
	timer := time.NewTimer(m.startup)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-t.Done():
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.LaunchID != launchID || s.State != proto.StateStarting {
		return
	}
	s.wait(proto.WaitStartup, "")
	m.tell(s)
	m.changed(s)
}
