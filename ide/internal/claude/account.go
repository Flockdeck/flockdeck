package claude

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// NoCwdSearch in a child's environment keeps Windows' cmd.exe from running a
// program found in the working folder: an npm shim's bare `node`, say.
const NoCwdSearch = "NoDefaultCurrentDirectoryInExePath=1"

// Account says which claude is installed and whether it is signed in. It is
// asked with the host's own environment, so no project's API key counts as a
// sign-in.
func (m *Manager) Account(ctx context.Context) proto.ClaudeStatus {
	var st proto.ClaudeStatus
	name := m.o.Program
	if name == "" {
		name = "claude"
	}
	exe, err := exec.LookPath(name)
	if err != nil {
		return st
	}
	st.Installed = true
	run := func(args ...string) []byte {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = environment(os.Environ(), m.goos, NoCwdSearch)
		sysproc.NoWindow(cmd)
		cmd.WaitDelay = time.Second
		// A signed out claude exits with an error and still answers.
		out, _ := cmd.Output()
		return out
	}
	version, _, _ := strings.Cut(strings.TrimSpace(string(run("--version"))), " ")
	if version != "" {
		st.Version = shorten(version)
	}
	var auth struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal(run("auth", "status"), &auth) == nil {
		st.SignedIn = auth.LoggedIn
	}
	return st
}
