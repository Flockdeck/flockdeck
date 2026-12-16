package claude

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/hostwait"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Account says which claude is installed and whether it is signed in, for
// the project projectID ("" for none), whose saved keys count as well as the
// host's own. It names the project's provider when that is not Anthropic,
// whose sessions need no sign-in.
func (m *Manager) Account(ctx context.Context, projectID string) proto.ClaudeStatus {
	var saved []string
	if m.o.Keys != nil && projectID != "" {
		saved = m.o.Keys(projectID)
	}
	st := account(ctx, m.o.Program, m.goos, saved)
	if projectID != "" {
		if p, _, err := provider.Choose(m.findProvider, provider.Choice{}, provider.Choice{}, m.projectChoice(projectID)); err == nil && !p.IsDefault() {
			st.Provider = p.Name
		}
	}
	return st
}

// Inspect is Account for the claude found on PATH, without a Manager. It
// asks only `claude --version` and `claude auth status`, which change nothing.
func Inspect(ctx context.Context) proto.ClaudeStatus {
	return account(ctx, "", runtime.GOOS, nil)
}

// account is the status of the claude called name. saved are the variables
// saved in Flockdeck for the project asked about.
func account(ctx context.Context, name, goos string, saved []string) proto.ClaudeStatus {
	var st proto.ClaudeStatus
	exe, err := findProgram(name)
	if err != nil {
		return st
	}
	st.Installed = true
	// A key is never tried: that would call out.
	st.APIKey = signsIn(os.Environ(), goos) || signsIn(saved, goos) || apiKeyHelper(claudeHome())
	run := func(args ...string) []byte {
		ctx, cancel := context.WithTimeout(ctx, hostwait.Long)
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
	markTooOld(&st)
	var auth struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal(run("auth", "status"), &auth) == nil {
		st.SignedIn = auth.LoggedIn
	}
	return st
}

// markTooOld names the version Flockdeck needs in st when its Claude Code is
// known to be older.
func markTooOld(st *proto.ClaudeStatus) {
	if st.Version != "" && !Supports(st.Version) {
		st.Needs = MinVersion
	}
}

// credentialVars are the variables Claude Code signs in with.
var credentialVars = []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}

// SignsIn says whether env, as NAME=value entries, gives a variable Claude
// Code signs in with a value.
func SignsIn(env []string) bool { return signsIn(env, runtime.GOOS) }

func signsIn(env []string, goos string) bool {
	for _, kv := range env {
		if _, value, _ := strings.Cut(kv, "="); value != "" && slices.Contains(credentialVars, envName(kv, goos)) {
			return true
		}
	}
	return false
}

// keyedLaunch says whether a launch with env signs in to Anthropic other
// than with a subscription: a key or token Claude Code prefers to the
// sign-in, a cloud provider, or an apiKeyHelper. A subscription's token
// (CLAUDE_CODE_OAUTH_TOKEN) is not one.
func keyedLaunch(env []string, goos string) bool {
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if value == "" {
			continue
		}
		switch envName(name, goos) {
		case "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX":
			return true
		}
	}
	return apiKeyHelper(claudeHome())
}

// apiKeyHelper says whether the user's Claude settings in home name an
// apiKeyHelper, a program Claude Code runs for its key.
func apiKeyHelper(home string) bool {
	var helper string
	_ = json.Unmarshal(userSettings(home)["apiKeyHelper"], &helper)
	return strings.TrimSpace(helper) != ""
}
