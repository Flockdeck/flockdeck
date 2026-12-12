package claude

import (
	"strings"
	"unicode"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Claude may ask something in its pane before it starts: whether a folder is
// trusted, whether to run with permissions bypassed, whether to use the MCP
// servers a project names. It sends no hook until that is answered, as
// SessionStart comes after. A launch still starting whose screen shows one of
// these questions is marked as waiting on a startup prompt, so that the user,
// and the parent of a helper, know to look at its pane. A start that is only
// slow shows none of them and stays starting. The phrases are Claude Code's
// own words for each.
var startupPrompts = []string{
	"Quick safety check", // is this a project you created or one you trust?
	"trust this folder",
	"Yes, I trust",
	"Yes, I accept", // bypass permissions mode
	"New MCP server",
}

// showsStartupPrompt says whether text, from a launch's screen, holds one of
// Claude's questions before it starts. Spaces are ignored, as a screen may
// move the cursor between words instead of writing one.
func showsStartupPrompt(text string) bool {
	flat := withoutSpace(text)
	for _, p := range startupFlat {
		if strings.Contains(flat, p) {
			return true
		}
	}
	return false
}

// startupFlat is startupPrompts without their white space.
var startupFlat = func() []string {
	out := make([]string, len(startupPrompts))
	for i, p := range startupPrompts {
		out[i] = withoutSpace(p)
	}
	return out
}()

func withoutSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// heldAtStartup marks a launch that is still starting as waiting on a startup
// prompt. A screen read from an earlier launch changes nothing.
func (m *Manager) heldAtStartup(s *session, launchID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.LaunchID != launchID || s.State != proto.StateStarting {
		return
	}
	s.wait(proto.WaitStartup, "")
	s.begin()
	m.tell(s)
	m.changed(s)
}
