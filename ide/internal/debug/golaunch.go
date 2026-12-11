package debug

import (
	"fmt"
	"slices"
	"strings"
)

// GoLaunch is what Delve is asked to launch: a package built and run, or its
// tests, with build flags and the program's arguments.
type GoLaunch struct {
	Mode       string // debug or test
	Program    string
	Args       []string
	BuildFlags []string
}

// Build flags of go run and go test that take the next word as their value.
var valueFlags = []string{
	"asmflags", "buildmode", "compiler", "coverpkg", "covermode", "exec", "gccgoflags", "gcflags",
	"installsuffix", "ldflags", "mod", "modfile", "o", "overlay", "p", "pgo", "pkgdir", "tags", "toolexec",
}

// Flags of go test that the test binary takes as -test.<name>.
var testFlags = []string{
	"bench", "benchmem", "benchtime", "count", "cpu", "failfast", "fullpath", "list", "parallel",
	"run", "short", "shuffle", "skip", "timeout", "v",
}

// Characters that would make a command more than one plain program for a shell.
const shellSyntax = "|&;<>$`(){}*?[]~\\"

// ParseGo reads a run configuration's command as go run or go test with one
// package. Anything else is refused with what can be debugged.
func ParseGo(command string) (GoLaunch, error) {
	words, err := splitWords(command)
	if err != nil {
		return GoLaunch{}, err
	}
	if len(words) < 2 || words[0] != "go" || (words[1] != "run" && words[1] != "test") {
		return GoLaunch{}, fmt.Errorf("only a go run or go test command can be debugged")
	}
	l := GoLaunch{Mode: map[string]string{"run": "debug", "test": "test"}[words[1]]}
	rest := words[2:]
	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		flag := rest[0]
		rest = rest[1:]
		name, _, hasValue := strings.Cut(strings.TrimLeft(flag, "-"), "=")
		if l.Mode == "test" && slices.Contains(testFlags, name) {
			// A test flag before the package, as in go test -v ./x.
			l.Args = append(l.Args, "-test."+strings.TrimLeft(flag, "-"))
			if !hasValue && name != "v" && name != "short" && name != "failfast" && name != "benchmem" && name != "fullpath" && len(rest) > 0 {
				l.Args = append(l.Args, rest[0])
				rest = rest[1:]
			}
			continue
		}
		l.BuildFlags = append(l.BuildFlags, flag)
		if !hasValue && slices.Contains(valueFlags, name) {
			if len(rest) == 0 {
				return GoLaunch{}, fmt.Errorf("%s needs a value", flag)
			}
			l.BuildFlags = append(l.BuildFlags, rest[0])
			rest = rest[1:]
		}
	}
	if len(rest) == 0 {
		l.Program = "."
	} else {
		l.Program, rest = rest[0], rest[1:]
	}
	if l.Mode == "debug" && strings.HasSuffix(l.Program, ".go") && len(rest) > 0 && strings.HasSuffix(rest[0], ".go") {
		return GoLaunch{}, fmt.Errorf("debug a package rather than a list of files")
	}
	for i := 0; i < len(rest); i++ {
		w := rest[i]
		name, _, _ := strings.Cut(strings.TrimLeft(w, "-"), "=")
		if l.Mode == "test" && strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "-test.") && slices.Contains(testFlags, name) {
			w = "-test." + strings.TrimLeft(w, "-")
		}
		l.Args = append(l.Args, w)
	}
	return l, nil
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
				return nil, fmt.Errorf("a command with %q inside quotes cannot be debugged", r)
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
			return nil, fmt.Errorf("a command with %q cannot be debugged: give the go command alone", r)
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
