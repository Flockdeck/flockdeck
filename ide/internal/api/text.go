package api

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hidden reports whether s holds a character a screen would not show, and so
// could pass for something it is not. allowed lists the exceptions.
func Hidden(s, allowed string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return !strings.ContainsRune(allowed, r) && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r) ||
			r >= 0x2028 && r <= 0x2029 || r >= 0x2060 && r <= 0x206f || r >= 0xe0000 && r <= 0xe007f)
	}) >= 0
}

// Clip returns at most n bytes of s, cut between characters.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
