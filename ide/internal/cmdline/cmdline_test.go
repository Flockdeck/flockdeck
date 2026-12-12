package cmdline

import (
	"reflect"
	"testing"
)

func TestWordsSplitsAsAShellSplitsPlainWords(t *testing.T) {
	cases := []struct {
		command string
		want    []string
	}{
		{"go run .", []string{"go", "run", "."}},
		{"  node   --test  ", []string{"node", "--test"}},
		{`go run -ldflags="-s -w" ./x "a b"`, []string{"go", "run", "-ldflags=-s -w", "./x", "a b"}},
		{`vitest -t 'it''s' ""`, []string{"vitest", "-t", "its", ""}},
	}
	for _, c := range cases {
		got, err := Words(c.command)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, %v; want %q", c.command, got, err, c.want)
		}
	}
}

func TestWordsRefusesWhatAShellWouldAct(t *testing.T) {
	for _, command := range []string{
		"go run . && echo done", "go run . | tee log", "go run . $PORT", `go run . "$HOME"`,
		"go run . > out.txt", "go run 'unclosed", "go test ./... ; rm x", "node --test *.js", "vitest `x`",
	} {
		if _, err := Words(command); err == nil {
			t.Errorf("%s was accepted", command)
		}
	}
}

// A word a shell would read as more than itself is quoted for that shell, and
// PowerShell runs a quoted program after &.
func TestLinesAreQuotedForTheirShell(t *testing.T) {
	for _, c := range []struct {
		shell Shell
		exe   string
		args  []string
		want  string
	}{
		{POSIX, "js-debug-adapter", []string{"/tmp/flockdeck-dap-1/dap.sock"}, "js-debug-adapter /tmp/flockdeck-dap-1/dap.sock"},
		{POSIX, "node", []string{"/home/a b/it's.js"}, `node '/home/a b/it'\''s.js'`},
		{PowerShell, "node", []string{`C:\js debug\dapDebugServer.js`, "9229", "127.0.0.1"}, `node 'C:\js debug\dapDebugServer.js' 9229 127.0.0.1`},
		{PowerShell, `C:\Tools\js-debug-adapter.cmd`, []string{"9229"}, `& 'C:\Tools\js-debug-adapter.cmd' 9229`},
		{PowerShell, "dlv", []string{"dap", "--client-addr=127.0.0.1:5000"}, "dlv dap --client-addr=127.0.0.1:5000"},
	} {
		if got := Line(c.shell, c.exe, c.args); got != c.want {
			t.Errorf("got %s, want %s", got, c.want)
		}
	}
}
