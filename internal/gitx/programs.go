package gitx

import (
	"strings"
	"unicode"
)

// clean drops control characters (a line break included) and the characters
// that change the direction text is drawn in, and cuts s to max characters.
func clean(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u200e' || r == '\u200f' || r == '\u061c' ||
			(r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069') {
			continue
		}
		if n == max {
			b.WriteString("\u2026")
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// lfsFilters are the three entries `git lfs install` writes, with the values it
// writes.
var lfsFilters = map[string]string{
	"filter.lfs.clean":   "git-lfs clean -- %f",
	"filter.lfs.smudge":  "git-lfs smudge -- %f",
	"filter.lfs.process": "git-lfs filter-process",
}

// StandardLFSFilter reports whether a configuration entry is one of the three
// that `git lfs install` writes, with exactly the value it writes. It is common
// enough in a user's own configuration that asking about it would make both the
// check on Flockdeck's own git commands and auto-review pointless for everyone
// who has Git LFS. Only these exact values are let through: the value is run by
// a shell, so anything added to it is a program of its own.
func StandardLFSFilter(key, value string) bool {
	want, ok := lfsFilters[key]
	return ok && value == want
}
