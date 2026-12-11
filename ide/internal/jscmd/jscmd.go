// Package jscmd reads a run configuration's command as a node --test or a
// vitest command, for the test runner, which runs them itself with a
// machine-readable reporter instead of typing the command into a shell.
// Only plain words are taken: anything a shell would act on is refused.
package jscmd

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/cmdline"
)

// Kind is which test runner a command runs.
type Kind string

const (
	Node   Kind = "node"
	Vitest Kind = "vitest"
)

// Command is a node --test or vitest command: its options, each with its
// value, and the files or filters it names.
type Command struct {
	Kind    Kind
	Options []Option
	Files   []string
}

// Option is an option as written: --name=value, or --name and its value as
// the next word.
type Option struct {
	Name, Value string
	// Apart is true for a value written as the next word.
	Apart bool
}

func (o Option) words() []string {
	switch {
	case o.Apart:
		return []string{o.Name, o.Value}
	case o.Value != "":
		return []string{o.Name + "=" + o.Value}
	}
	return []string{o.Name}
}

// has says whether the command has an option of that name.
func (c Command) has(name string) bool {
	return slices.ContainsFunc(c.Options, func(o Option) bool { return o.Name == name })
}

// Options that take the next word as their value, when not written with =.
var (
	nodeValued   = []string{"--test-name-pattern", "--test-skip-pattern", "--test-reporter", "--test-reporter-destination", "--test-concurrency", "--test-timeout", "--test-shard", "--import", "--require", "-r", "--loader", "--experimental-loader", "--env-file", "--conditions", "-C"}
	vitestValued = []string{"-t", "--testNamePattern", "--reporter", "--outputFile", "-c", "--config", "-r", "--root", "--dir", "--project", "--environment", "--pool", "--shard", "--mode", "--exclude", "--maxWorkers", "--minWorkers", "--testTimeout", "--retry", "--bail", "--sequence.seed"}
)

// What runs vitest from the project's own install, before the word vitest.
var launchers = [][]string{{}, {"npx"}, {"pnpm"}, {"pnpm", "exec"}, {"yarn"}, {"yarn", "exec"}, {"bunx"}, {"npm", "exec"}, {"npm", "exec", "--"}}

// Parse reads a command as node --test or vitest. Anything else is refused.
func Parse(command string) (Command, error) {
	words, err := cmdline.Words(command)
	if err != nil {
		return Command{}, err
	}
	if len(words) > 0 && words[0] == "node" {
		c := split(Node, words[1:], nodeValued)
		if !c.has("--test") {
			return Command{}, fmt.Errorf("only node --test runs in the test runner")
		}
		return c, nil
	}
	for _, l := range slices.Backward(launchers) {
		if len(words) <= len(l) || !slices.Equal(words[:len(l)], l) || words[len(l)] != "vitest" {
			continue
		}
		rest := words[len(l)+1:]
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			switch rest[0] {
			case "run", "watch", "dev":
				rest = rest[1:]
			case "bench", "related", "list", "typecheck", "init":
				return Command{}, fmt.Errorf("vitest %s does not run in the test runner", rest[0])
			}
		}
		return split(Vitest, rest, vitestValued), nil
	}
	return Command{}, fmt.Errorf("only a node --test or vitest command runs in the test runner")
}

// split sorts words into options, each with its value, and files.
func split(k Kind, words, valued []string) Command {
	c := Command{Kind: k}
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") || w == "-" {
			c.Files = append(c.Files, w)
			continue
		}
		name, value, joined := strings.Cut(w, "=")
		o := Option{Name: name, Value: value}
		if !joined && slices.Contains(valued, w) && i+1 < len(words) {
			i++
			o.Value, o.Apart = words[i], true
		}
		c.Options = append(c.Options, o)
	}
	return c
}

// words is the options but those named, as words.
func words(options []Option, names ...string) []string {
	var out []string
	for _, o := range options {
		if !slices.Contains(names, o.Name) {
			out = append(out, o.words()...)
		}
	}
	return out
}

// NodeArgs is node's arguments: the command's options with the JUnit
// reporter to stdout, then files, those picked if any. A pattern picks tests by name.
func NodeArgs(c Command, files []string, pattern string) []string {
	drop := []string{"--test-reporter", "--test-reporter-destination"}
	if pattern != "" {
		drop = append(drop, "--test-name-pattern", "--test-skip-pattern")
	}
	opts := words(c.Options, drop...)
	if pattern != "" {
		opts = append(opts, "--test-name-pattern="+pattern)
	}
	if files == nil {
		files = c.Files
	}
	// node takes the options before the files.
	return append(append(opts, "--test-reporter=junit", "--test-reporter-destination=stdout"), files...)
}

// VitestArgs is vitest's arguments after its script: one run, with the JSON
// reporter to stdout, and files, those picked if any. A pattern picks tests
// by their full name.
func VitestArgs(c Command, files []string, pattern string) []string {
	drop := []string{"--reporter", "--outputFile", "--watch", "-w", "--ui", "--open"}
	if pattern != "" {
		drop = append(drop, "-t", "--testNamePattern")
	}
	opts := words(c.Options, drop...)
	if pattern != "" {
		opts = append(opts, "--testNamePattern="+pattern)
	}
	if files == nil {
		files = c.Files
	}
	return append(append([]string{"run", "--reporter=json"}, opts...), files...)
}
