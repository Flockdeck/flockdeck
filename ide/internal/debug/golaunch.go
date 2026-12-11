package debug

import (
	"fmt"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/gocmd"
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
