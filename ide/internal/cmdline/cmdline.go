// Package cmdline reads a run configuration's command as the plain words of
// one program, for the parts of the host that run a program themselves
// instead of typing the command into a shell.
package cmdline

import (
	"fmt"
	"strings"
)

// Characters that would make a command more than one plain program for a shell.
const shellSyntax = "|&;<>$`(){}*?[]~\\"

// Words splits a command as a shell would split plain words, with ' and
// " quotes, and refuses anything else a shell would act on.
func Words(command string) ([]string, error) {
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
			return nil, fmt.Errorf("a command with %q cannot be run this way: give the command alone", r)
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
