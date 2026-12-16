// Package redacttest holds the secrets Flockdeck must never write to a log or
// a report, each in a line as a program would print it, for the tests of
// every writer that goes through redact.
package redacttest

import (
	"strings"
	"testing"
)

// A Secret is a value that must not be written, in a line that holds it.
type Secret struct {
	Name, Line, Value string
}

// Secrets are the known shapes. A test writes each Line where it writes a
// log line and checks with Leaked that no Value came out.
var Secrets = []Secret{
	{"host token", "serving at http://127.0.0.1:5/#t=0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0", "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"},
	{"Anthropic API key", "ANTHROPIC_API_KEY=sk-ant-api03-Xy7_abcdEFGH1234-ijkl", "Xy7_abcdEFGH1234"},
	{"Anthropic auth token", "env ANTHROPIC_AUTH_TOKEN=ollama-local-77 ANTHROPIC_BASE_URL=http://127.0.0.1:11434", "ollama-local-77"},
	{"Claude OAuth token", `CLAUDE_CODE_OAUTH_TOKEN="oat01-Qw9eRt7yUi"`, "oat01-Qw9eRt7yUi"},
	{"provider key in JSON", `{"name":"work","api_key": "pk-live-55aa77bb"}`, "pk-live-55aa77bb"},
	{"relay key", "relay: RELAY_KEY=rk_9f8e7d6c5b4a", "rk_9f8e7d6c5b4a"},
	{"git credentials in a remote", "fatal: unable to access 'https://jmw:s3cretPass@git.example.com/team/app.git/': 403", "s3cretPass"},
	{"git token as the user", "remote: https://ghp_A1b2C3d4E5f6G7h8@github.com/o/r.git", "A1b2C3d4E5f6G7h8"},
	{"GitHub fine-grained token", "push failed with github_pat_11ABCDEFG0123456789_abcdef", "11ABCDEFG0123456789"},
	{"GitLab token", "glpat-Zz1Yy2Xx3Ww4Vv5Uu6", "Zz1Yy2Xx3Ww4Vv5Uu6"},
	{"AWS access key", "found AKIAIOSFODNN7EXAMPLE in .env", "AKIAIOSFODNN7EXAMPLE"},
	{"bearer token", "Authorization: Bearer abcdefgh12345", "abcdefgh12345"},
	{"basic credentials", "authorization: Basic dXNlcjpwYXNzd29yZA==", "dXNlcjpwYXNzd29yZA"},
	{"JSON web token", "session eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl rejected", "eyJzdWIiOiIxIn0"},
	{"pairing link secret", "pair at https://relay.example/p#k=Zm9vYmFyYmF6cXV4MTIz&r=abc", "Zm9vYmFyYmF6cXV4MTIz"},
	{"join code flag", "running flockdeck remote enable -relay https://relay.example -join ABCD-EFGH", "ABCD-EFGH"},
	{"join code", "made join code WXYZ-2345 for the laptop", "WXYZ-2345"},
	{"invite", "flockdeck remote enable --invite=INV-77QQ-RR", "INV-77QQ-RR"},
	{"OAuth code", "callback ?code=4/0AeanS0abc-def&state=1", "0AeanS0abc"},
	{"passkey", `passkey: "pk_cred_88zz"`, "pk_cred_88zz"},
	{"password", "password=hunter2hunter2", "hunter2hunter2"},
	{"private key", "-----BEGIN PRIVATE KEY-----\nMC4CAQAwBQYDK2VwBCIEIA\n-----END PRIVATE KEY-----", "MC4CAQAwBQYDK2VwBCIEIA"},
	{"long key", "blob Qm9ndXNLZXlNYXRlcmlhbDEyMzQ1Njc4OTBhYmNkZWZH", "Qm9ndXNLZXlNYXRlcmlhbDEyMzQ1Njc4OTBhYmNkZWZH"},
}

// Lines are every Secret's Line, one to a line.
func Lines() string {
	var b strings.Builder
	for _, s := range Secrets {
		b.WriteString(s.Line + "\n")
	}
	return b.String()
}

// Leaked fails t for each Secret whose Value is in text.
func Leaked(t testing.TB, text string) {
	t.Helper()
	for _, s := range Secrets {
		if strings.Contains(text, s.Value) {
			t.Errorf("the %s reached the text: %q", s.Name, s.Value)
		}
	}
}
