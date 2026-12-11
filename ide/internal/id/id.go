// Package id makes random identifiers.
package id

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
)

// New returns n random bytes in hex.
func New(n int) string {
	b := make([]byte, n)
	rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// Valid reports whether s is safe as an id: as part of a file name, as a
// command-line argument and in a URL's query. It is 1 to 64 letters, digits,
// - and _, and does not start with -.
func Valid(s string) bool {
	if s == "" || len(s) > 64 || s[0] == '-' {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) < 0
}
