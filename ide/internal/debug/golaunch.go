package debug

import (
	"fmt"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/cmdline"
	"github.com/jmwri/flockdeck/ide/internal/gocmd"
	"github.com/jmwri/flockdeck/ide/proto"
)

// GoLaunch is what Delve is asked to launch: a package built and run, or its
// tests, with build flags and the program's arguments.
type GoLaunch struct {
	Mode       string // debug or test
	Program    string
	Args       []string
	BuildFlags []string
}

// ParseGo reads a run configuration's command as go run or go test with one
// package. Anything else is refused with what can be debugged.
func ParseGo(command string) (GoLaunch, error) {
	c, err := gocmd.Parse(command)
	if err != nil {
		return GoLaunch{}, err
	}
	l := GoLaunch{Mode: map[string]string{"run": "debug", "test": "test"}[c.Verb], Program: ".", Args: c.Args, BuildFlags: c.BuildFlags}
	switch {
	case len(c.Packages) > 1:
		return GoLaunch{}, fmt.Errorf("debug one package at a time")
	case len(c.Packages) == 1:
		l.Program = c.Packages[0]
	}
	if l.Mode == "debug" && strings.HasSuffix(l.Program, ".go") && len(l.Args) > 0 && strings.HasSuffix(l.Args[0], ".go") {
		return GoLaunch{}, fmt.Errorf("debug a package rather than a list of files")
	}
	return l, nil
}

// delve debugs a Go program. It connects to the host, at an address the
// host listens on, rather than the host to it.
type delve struct{ launch GoLaunch }

func (delve) Open() (Link, string, error) {
	e, err := listen()
	if err != nil {
		return nil, "", err
	}
	return e, cmdline.Line(typedShell, "dlv", []string{"dap", "--client-addr=" + e.Addr}), nil
}

func (d delve) Launch(_, at string) map[string]any {
	args := map[string]any{
		"request": "launch", "mode": d.launch.Mode, "program": d.launch.Program, "args": append([]string{}, d.launch.Args...), "cwd": at,
		"maxStringLen": 1000, "maxArrayValues": proto.MaxDebugVariables,
	}
	if len(d.launch.BuildFlags) > 0 {
		args["buildFlags"] = quoteFlags(d.launch.BuildFlags)
	}
	return args
}

func (delve) ID() string { return "go" }

// WatchContext is watch: Delve reads values there, and calls a function only
// for an expression starting with call, which watchable refuses.
func (delve) WatchContext() string { return "watch" }

func (delve) Children() bool { return false }

// LaunchWithin is long enough for go build of a large program, which Delve
// runs before it answers the launch.
func (delve) LaunchWithin() time.Duration { return 10 * time.Minute }

// quoteFlags joins build flags for Delve, which splits them as a shell does.
func quoteFlags(flags []string) string {
	out := make([]string, len(flags))
	for i, f := range flags {
		if strings.ContainsAny(f, " \t'\"") {
			f = `"` + strings.ReplaceAll(f, `"`, `\"`) + `"`
		}
		out[i] = f
	}
	return strings.Join(out, " ")
}
