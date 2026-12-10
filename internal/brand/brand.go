// Package brand holds what Flockdeck's websites show of the product itself:
// the icons, the two typefaces with their licences, and the wordmark. The
// site and the docs serve the same files from here.
package brand

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"path"
)

//go:embed favicon.svg favicon.ico apple-touch-icon.png fonts
var files embed.FS

//go:embed tokens.css
var tokens []byte

// tokensMark is the line a site's style sheet holds where the tokens go.
var tokensMark = []byte("/* tokens */\n")

// WithTokens is the style sheet css with the design's tokens, the :root block
// both sites share, in place of its "/* tokens */" line. A sheet without
// exactly one such line is an error rather than a site without its colours.
func WithTokens(css []byte) ([]byte, error) {
	if n := bytes.Count(css, tokensMark); n != 1 {
		return nil, fmt.Errorf("the style sheet has %d %q lines, not one", n, bytes.TrimSpace(tokensMark))
	}
	return bytes.Replace(css, tokensMark, tokens, 1), nil
}

// Asset is one file a site serves under Name.
type Asset struct {
	Name string
	Body []byte
	// Text says the file is text (an SVG, a licence), which a site writes
	// with LF line endings. Anything else is written exactly as it is.
	Text bool
}

// Assets are every file in the package, by the name each is served under.
func Assets() ([]Asset, error) {
	var out []Asset
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		ext := path.Ext(name)
		out = append(out, Asset{Name: name, Body: body, Text: ext == ".svg" || ext == ".txt"})
		return nil
	})
	return out, err
}

// File is the asset served under name.
func File(name string) ([]byte, error) { return files.ReadFile(name) }

// Wordmark is the mark at 20px, inline so a page header does not wait on a
// request to draw its own name. The geometry is the icon's.
const Wordmark template.HTML = `<svg viewBox="0 0 32 32" width="20" height="20" aria-hidden="true">` +
	`<circle fill="#93A1A9" cx="9" cy="5.5" r="3.3"/>` +
	`<circle fill="#93A1A9" cx="16" cy="10.75" r="3.3"/>` +
	`<circle fill="#93A1A9" cx="16" cy="21.25" r="3.3"/>` +
	`<circle fill="#93A1A9" cx="9" cy="26.5" r="3.3"/>` +
	`<circle fill="#4FD1DB" cx="23" cy="16" r="3.3"/>` +
	`</svg>`
