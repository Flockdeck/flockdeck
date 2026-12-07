package claude

// stopBackground takes the list a Stop carries as the truth of what is still
// running: subagents that ended without saying so are forgotten.
func (s *session) stopBackground(e Event) {
	running := 0
	for _, t := range e.BackgroundTask {
		switch t.Status {
		case "completed", "failed", "killed", "stopped":
		default:
			running++
		}
	}
	s.agents, s.shells = nil, running
	s.Background = running
}

func (s *session) subagent(e Event) {
	if e.AgentID == "" {
		return
	}
	if e.Name == "SubagentStart" {
		if s.agents == nil {
			s.agents = map[string]bool{}
		}
		s.agents[e.AgentID] = true
	} else {
		if s.agents[e.AgentID] {
			delete(s.agents, e.AgentID)
		} else if s.shells > 0 {
			// One the last Stop listed.
			s.shells--
		}
	}
	s.Background = s.shells + len(s.agents)
}
