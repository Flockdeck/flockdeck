// Package id makes random identifiers.
package id

import (
	"crypto/rand"
	"encoding/hex"
)

// New returns n random bytes in hex.
func New(n int) string {
	b := make([]byte, n)
	rand.Read(b) // never fails
	return hex.EncodeToString(b)
}
