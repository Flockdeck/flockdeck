package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
)

// Exit codes, the same for every command. A command that has one more says
// so in its own help.
const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

// exitCodesText closes the help of flockdeck and of each command.
const exitCodesText = "Exit codes: 0 done, 1 failed, 2 the command was not understood."

// wantsHelp reports whether args ask for a command's help.
func wantsHelp(args []string) bool {
	// help is a word only in first place: later it may be a device's name.
	if len(args) > 0 && args[0] == "help" {
		return true
	}
	for _, a := range args {
		switch a {
		case "-h", "-help", "--help":
			return true
		case "--":
			return false
		}
	}
	return false
}

// flags is a command's flag set. Its help is text, then each flag, then the
// exit codes; asked for, it goes to stdout, and after a mistake to stderr.
func flags(name, text string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { printHelp(fs.Output(), fs, text) }
	return fs
}

// printHelp writes text, the flags of fs described one per line, and the
// exit codes.
func printHelp(w io.Writer, fs *flag.FlagSet, text string) {
	fmt.Fprint(w, text)
	if fs != nil {
		var lines []string
		fs.VisitAll(func(f *flag.Flag) {
			arg, what := flag.UnquoteUsage(f)
			name := "--" + f.Name
			if arg != "" {
				name += " " + arg
			}
			if f.DefValue != "" && f.DefValue != "false" {
				what += " (default " + f.DefValue + ")"
			}
			lines = append(lines, fmt.Sprintf("  %-26s %s", name, what))
		})
		if len(lines) > 0 {
			fmt.Fprintf(w, "\nFlags:\n%s\n", strings.Join(lines, "\n"))
		}
	}
	fmt.Fprintf(w, "\n%s\n", exitCodesText)
}

// help prints a command's help to stdout when args ask for it, and reports
// whether they did.
func help(args []string, stdout io.Writer, fs *flag.FlagSet, text string) bool {
	if !wantsHelp(args) {
		return false
	}
	printHelp(stdout, fs, text)
	return true
}

// usageError says what was wrong with a command and where its help is.
func usageError(stderr io.Writer, command, problem string) int {
	fmt.Fprintf(stderr, "flockdeck: %s. Run flockdeck %s -h for its usage.\n", problem, command)
	return exitUsage
}

// sayError prints err as flockdeck's one style of error: what went wrong,
// then what to do, as sentences on one line.
func sayError(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, "flockdeck: "+sentenceEnd(err.Error()))
	return exitFail
}

// sentenceEnd ends text with a full stop, unless it already ends with one.
func sentenceEnd(text string) string {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasSuffix(text, ".") || strings.HasSuffix(text, "?") || strings.HasSuffix(text, "!") {
		return text
	}
	return text + "."
}
