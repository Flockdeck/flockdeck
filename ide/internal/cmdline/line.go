package cmdline

import (
	"strings"
	"unicode"
)

// Shell is a shell a command line is typed into.
type Shell int

const (
	// POSIX is sh and the shells that quote as it does, Git Bash among them.
	POSIX Shell = iota
	// PowerShell also reads typographic quotes as quotes, and runs a quoted
	// program only after &.
	PowerShell
)

// Line is the command line that runs exe with args in shell, each word quoted
// as that shell needs, so that none is read as more than one argument or as
// anything but text.
func Line(shell Shell, exe string, args []string) string {
	quote, call := shQuote, ""
	if shell == PowerShell {
		quote = psQuote
		if !plain(exe) {
			call = "& "
		}
	}
	words := append([]string{exe}, args...)
	for i, w := range words {
		if !plain(w) {
			words[i] = quote(w)
		}
	}
	return call + strings.Join(words, " ")
}

// plain is a word no shell reads as anything but itself.
func plain(s string) bool {
	return s != "" && s[0] != '~' && strings.IndexFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(":/._-+=", r)
	}) < 0
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func psQuote(s string) string {
	return "'" + strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’", "‚", "‚‚", "‛", "‛‛").Replace(s) + "'"
}
