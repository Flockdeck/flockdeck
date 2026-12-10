// Package siteout writes the files of a generated website: what cmd/sitegen
// and cmd/docgen have in common once their pages are made.
package siteout

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// LF is text with Windows line endings made plain ones. A Windows checkout
// hands embedded text over with CRLF, and a site should be the same bytes
// whichever machine generates it.
func LF(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }

// Write puts body at name, a slash-separated path under out, making the
// folders it needs.
func Write(out, name string, body []byte) error {
	path := filepath.Join(out, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create the folder for %s: %w", name, err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}
