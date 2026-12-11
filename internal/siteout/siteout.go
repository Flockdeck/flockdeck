// Package siteout writes the files of a generated website: what cmd/sitegen
// and cmd/docgen have in common once their pages are made.
package siteout

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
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

// Fingerprint is name with the start of its content's SHA-256 put before the
// extension: site.css becomes site.3f9c2a1b7e.css.
//
// A changed file gets a new name, so a browser holding the old one can never
// show it in place of the new: both sites' nginx serve these names as
// immutable, for a year, and the pages that name them as no-cache, so a visit
// after a deploy asks for the new pages and, through them, the new files.
// Nobody has to clear a cache to see an update.
func Fingerprint(name string, body []byte) string {
	sum := sha256.Sum256(body)
	ext := path.Ext(name)
	return strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:])[:10] + ext
}

// HashedName matches a name Fingerprint gives.
var HashedName = regexp.MustCompile(`\.[0-9a-f]{10}\.[a-z0-9]+$`)
