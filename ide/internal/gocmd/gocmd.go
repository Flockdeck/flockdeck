// Package gocmd reads a run configuration's command as the go command it is,
// for the debugger and the test runner, which run Go programs themselves
// instead of typing the command into a shell. Only plain words are taken:
// anything a shell would act on is refused.
package gocmd

import (
	"fmt"
	"slices"
	"strings"
)

// Command is a go run or go test command, its words sorted by what they are.
type Command struct {
	Verb string // run or test
	// BuildFlags are the go command's own flags, each value in the word after
	// its flag or joined with =.
	BuildFlags []string
	// Packages is what is built: for go run, its one package or file; for go
	// test, every package named, or none for the current one.
	Packages []string
	// Args are the program's arguments. For go test they are the test
	// binary's, with each test flag spelled -test.<name>.
	Args []string
}

// Build flags of go run and go test that take the next word as their value.
var valueFlags = []string{
	"asmflags", "buildmode", "compiler", "coverpkg", "covermode", "exec", "gccgoflags", "gcflags",
	"installsuffix", "ldflags", "mod", "modfile", "o", "overlay", "p", "pgo", "pkgdir", "tags", "toolexec",
}

// Flags of go test that the test binary takes as -test.<name>.
var testFlags = []string{
	"bench", "benchmem", "benchtime", "count", "cpu", "failfast", "fullpath", "json", "list", "parallel",
	"run", "short", "shuffle", "skip", "timeout", "v",
}

// Test flags that take no value.
var testSwitches = []string{"v", "short", "failfast", "benchmem", "fullpath", "json"}

// Characters that would make a command more than one plain program for a shell.
const shellSyntax = "|&;<>$`(){}*?[]~\\"

// Parse reads a command as go run or go test. Anything else is refused.
func Parse(command string) (Command, error) {
	words, err := splitWords(command)
	if err != nil {
		return Command{}, err
	}
	if len(words) < 2 || words[0] != "go" || (words[1] != "run" && words[1] != "test") {
		return Command{}, fmt.Errorf("only a go run or go test command can be run this way")
	}
	c := Command{Verb: words[1]}
	test := c.Verb == "test"
	rest := words[2:]
	// A test flag after the packages goes to the binary, as does one before them.
	testFlag := func(w string) bool {
		name, _, _ := strings.Cut(strings.TrimLeft(w, "-"), "=")
		return test && strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "-test.") && slices.Contains(testFlags, name)
	}
	takeTestFlag := func() {
		flag := rest[0]
		rest = rest[1:]
		name, _, hasValue := strings.Cut(strings.TrimLeft(flag, "-"), "=")
		c.Args = append(c.Args, "-test."+strings.TrimLeft(flag, "-"))
		if !hasValue && !slices.Contains(testSwitches, name) && len(rest) > 0 {
			c.Args, rest = append(c.Args, rest[0]), rest[1:]
		}
	}
	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		if testFlag(rest[0]) {
			takeTestFlag()
			continue
		}
		flag := rest[0]
		rest = rest[1:]
		c.BuildFlags = append(c.BuildFlags, flag)
		name, _, hasValue := strings.Cut(strings.TrimLeft(flag, "-"), "=")
		if !hasValue && slices.Contains(valueFlags, name) {
			if len(rest) == 0 {
				return Command{}, fmt.Errorf("%s needs a value", flag)
			}
			c.BuildFlags, rest = append(c.BuildFlags, rest[0]), rest[1:]
		}
	}
	switch {
	case !test && len(rest) > 0:
		c.Packages, rest = rest[:1], rest[1:]
	case test:
		for len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			c.Packages, rest = append(c.Packages, rest[0]), rest[1:]
		}
	}
	for len(rest) > 0 {
		if test && rest[0] == "-args" {
			// The rest is the test binary's, as written.
			c.Args = append(c.Args, rest...)
			break
		}
		if testFlag(rest[0]) {
			takeTestFlag()
			continue
		}
		c.Args, rest = append(c.Args, rest[0]), rest[1:]
	}
	return c, nil
}

// splitWords splits a command as a shell would split plain words, with ' and
// " quotes, and refuses anything else a shell would act on.
func splitWords(command string) ([]string, error) {
	var words []string
	var word strings.Builder
	inWord := false
	var quote rune
	for _, r := range command {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			if quote == '"' && strings.ContainsRune("$`\\", r) {
				return nil, fmt.Errorf("a command with %q inside quotes cannot be run this way", r)
			}
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		case strings.ContainsRune(shellSyntax, r):
			return nil, fmt.Errorf("a command with %q cannot be run this way: give the go command alone", r)
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("a quote is not closed")
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, nil
}
