package redact

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/redact/redacttest"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// Every known shape is hidden, and the name of what was hidden stays where
// the line had one, so the line still says what it was about.
func TestEveryKnownSecretIsHidden(t *testing.T) {
	for _, s := range redacttest.Secrets {
		got := Text(s.Line)
		redacttest.Leaked(t, got)
		if !strings.Contains(got, Hidden) {
			t.Errorf("%s: nothing hidden in %q", s.Name, got)
		}
	}
	for _, kept := range []string{"ANTHROPIC_AUTH_TOKEN=", "ANTHROPIC_BASE_URL=http://127.0.0.1:11434", "https://[hidden]@git.example.com/team/app.git", "-join [hidden]", "Authorization: Bearer [hidden]"} {
		if got := Text(redacttest.Lines()); !strings.Contains(got, kept) {
			t.Errorf("%q was not kept in:\n%s", kept, got)
		}
	}
}

// What only looks like a secret is left: paths, counts, exit codes and
// addresses without credentials.
func TestPlainTextIsKept(t *testing.T) {
	for _, plain := range []string{
		`open C:\Users\someone\a-very-long-folder-name-that-goes-on-and-on-and-on\x.go: access denied`,
		"claude exited with exit code: 1",
		"status code=404",
		"code=1",
		"code 3",
		"input_tokens=1234 output_tokens: 56",
		"git push https://github.com/o/r.git main",
		"ssh: git@github.com: permission denied",
		"waiting for the join to finish",
	} {
		if got := Text(plain); got != plain {
			t.Errorf("%q became %q", plain, got)
		}
	}
}

// An OAuth or pairing code is hidden; an exit or status code is not.
func TestACodeIsHiddenAndAnExitCodeKept(t *testing.T) {
	for _, c := range []struct {
		in     string
		hidden bool
	}{
		{"code=4/0AeanS0abc-def", true},
		{"?code=Zx81kQ92&state=1", true},
		{`"code": "a1b2c3d4e5"`, true},
		{"?code=4%2F0AeaYabc&state=1", true},
		{"code=ab12", true},
		{"code=4%2F", true},
		{"code=123456", true},
		{"code=12", false},
	} {
		got := Text(c.in)
		if c.hidden && (!strings.Contains(got, Hidden) || strings.Contains(got, "2F") || strings.Contains(got, "ab12")) {
			t.Errorf("%q was kept: %q", c.in, got)
		}
		if !c.hidden && got != c.in {
			t.Errorf("%q became %q", c.in, got)
		}
	}
}

// A logger writing through Writer writes no secret, and says it wrote all
// it was given.
func TestALoggerThroughWriterWritesNoSecret(t *testing.T) {
	var out bytes.Buffer
	logger := log.New(Writer(&out), "flockdeck: ", 0)
	for _, s := range redacttest.Secrets {
		logger.Printf("%s", s.Line)
	}
	redacttest.Leaked(t, out.String())
	if n, err := Writer(&out).Write([]byte("password=x\n")); n != len("password=x\n") || err != nil {
		t.Errorf("Write = %d, %v", n, err)
	}
}
