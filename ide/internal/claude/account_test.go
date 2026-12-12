package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// noKeyInTheEnvironment clears the variables Claude Code signs in with, as a
// machine running the tests may have them set.
func noKeyInTheEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range credentialVars {
		t.Setenv(name, "")
	}
}

// Any key Claude Code signs in with counts, without being tried: one in the
// host's environment or named by apiKeyHelper counts for every project, and
// one saved in Flockdeck for a project only for that project. The status
// says a key is set and never what it is.
func TestAnyKeyClaudeSignsInWithIsSaid(t *testing.T) {
	const secret = "sk-ant-must-not-show"
	cases := []struct {
		name       string
		env        string // a variable set in the host's environment
		helper     bool   // apiKeyHelper in Claude's settings
		saved      string // the variable saved for project p
		forP, forQ bool
	}{
		{name: "nothing set"},
		{name: "a key in the environment", env: "ANTHROPIC_API_KEY", forP: true, forQ: true},
		{name: "a token in the environment", env: "CLAUDE_CODE_OAUTH_TOKEN", forP: true, forQ: true},
		{name: "apiKeyHelper", helper: true, forP: true, forQ: true},
		{name: "a key saved for the project", saved: "ANTHROPIC_API_KEY", forP: true},
		{name: "another setting saved for the project", saved: "ANTHROPIC_BASE_URL"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			noKeyInTheEnvironment(t)
			if c.env != "" {
				t.Setenv(c.env, secret)
			}
			if c.helper {
				settings := `{"apiKeyHelper": "~/bin/print-key"}`
				if err := os.WriteFile(filepath.Join(f.claude, "settings.json"), []byte(settings), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			f.o.Keys = func(id string) []string {
				if c.saved != "" && id == "p" {
					return []string{c.saved + "=" + secret}
				}
				return nil
			}
			for project, want := range map[string]bool{"p": c.forP, "q": c.forQ} {
				st := f.Account(context.Background(), project)
				if st.APIKey != want {
					t.Errorf("for %s: a key is set = %v, want %v", project, st.APIKey, want)
				}
				if strings.Contains(st.Version, secret) {
					t.Errorf("the status shows the key: %+v", st)
				}
			}
		})
	}
}
