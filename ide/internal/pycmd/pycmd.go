// Package pycmd reads a run configuration's command as a pytest command, for
// the test runner, which runs it itself with a JUnit report instead of typing
// the command into a shell. Only plain words are taken: anything a shell would
// act on is refused.
package pycmd

import (
	"errors"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/cmdline"
)

// Command is a pytest command: the program and the words that run pytest,
// its options, each with its value, and the files or node ids it names.
type Command struct {
	// Program is what runs: pytest itself, or python with -m pytest.
	Program string
	Prefix  []string
	Options []Option
	Files   []string
}

// Option is an option as written: --name=value, -kvalue, or the option and
// its value as the next word.
type Option struct {
	Name, Value string
	Apart       bool
}

func (o Option) words() []string {
	if o.Apart {
		return []string{o.Name, o.Value}
	}
	return []string{o.Name}
}

// Options that take the next word as their value, when not written with =.
var valued = []string{"-k", "-m", "-o", "-p", "-c", "-W", "-n", "--rootdir", "--junitxml", "--junit-xml", "--tb", "--deselect", "--ignore", "--ignore-glob", "--log-level", "--maxfail", "--confcutdir", "--basetemp", "--override-ini", "--import-mode", "--durations"}

// Pythons that run pytest as a module.
var pythons = []string{"python", "python3", "py"}

// Parse reads a command as pytest, or python -m pytest. Anything else is refused.
func Parse(command string) (Command, error) {
	words, err := cmdline.Words(command)
	if err != nil {
		return Command{}, err
	}
	var c Command
	switch {
	case len(words) > 0 && words[0] == "pytest":
		c.Program, words = "pytest", words[1:]
	case len(words) > 2 && slices.Contains(pythons, words[0]) && words[1] == "-m" && words[2] == "pytest":
		c.Program, c.Prefix, words = words[0], []string{"-m", "pytest"}, words[3:]
	default:
		return Command{}, errors.New("only a pytest command runs in the test runner")
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") || w == "-" {
			c.Files = append(c.Files, w)
			continue
		}
		o := Option{Name: w}
		if slices.Contains(valued, w) && i+1 < len(words) {
			i++
			o.Value, o.Apart = words[i], true
		}
		c.Options = append(c.Options, o)
	}
	return c, nil
}

// named says whether an option is one of names, written as --name=value,
// -kvalue or apart.
func named(o Option, names ...string) bool {
	for _, n := range names {
		if o.Name == n || strings.HasPrefix(o.Name, n+"=") || (len(n) == 2 && n[1] != '-' && strings.HasPrefix(o.Name, n) && !strings.HasPrefix(o.Name, "--")) {
			return true
		}
	}
	return false
}

// value is an option's value however written: apart, after =, or after a
// short option's letter.
func value(o Option) string {
	switch {
	case o.Apart:
		return o.Value
	case strings.HasPrefix(o.Name, "--"):
		_, v, _ := strings.Cut(o.Name, "=")
		return v
	}
	return strings.TrimPrefix(o.Name[2:], "=")
}

// ownJUnit says whether an option chooses the JUnit report or its format,
// which the test runner chooses itself.
func ownJUnit(o Option) bool {
	return named(o, "--junitxml", "--junit-xml") || (named(o, "-o", "--override-ini") && strings.HasPrefix(value(o), "junit_"))
}

// Args is the program's arguments: the command's options with a JUnit report
// written to report, then files, or the node ids picked instead of the
// command's files and its -k.
func Args(c Command, report string, ids []string) []string {
	args := slices.Clone(c.Prefix)
	for _, o := range c.Options {
		if ownJUnit(o) || (ids != nil && named(o, "-k")) {
			continue
		}
		args = append(args, o.words()...)
	}
	args = append(args, "--junitxml="+report, "-o", "junit_family=xunit1")
	if ids == nil {
		ids = c.Files
	}
	return append(args, ids...)
}
