package claude

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Account says which claude is installed and whether it is signed in. It is
// asked with the host's own environment, so no project's API key counts as a
// sign-in.
func (m *Manager) Account(ctx context.Context) proto.ClaudeStatus {
	return account(ctx, m.o.Program, m.goos)
}

// Inspect is Account for the claude found on PATH, without a Manager. It
// asks only `claude --version` and `claude auth status`, which change nothing.
func Inspect(ctx context.Context) proto.ClaudeStatus {
	return account(ctx, "", runtime.GOOS)
}

func account(ctx context.Context, name, goos string) proto.ClaudeStatus {
	var st proto.ClaudeStatus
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
		cmd.Env = environment(os.Environ(), goos, sysproc.NoCwdSearch)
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
