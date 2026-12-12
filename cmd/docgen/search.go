package main

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
)

// The docs' search runs in the reader's browser, over an index written here:
// one entry for each part of each page, a part being the text under one
// heading. search.js fetches the index from the docs' own host the first time
// the search box is used, and asks nothing of anyone else.

// searchEntry is one part of a page, as the index gives it to search.js.
type searchEntry struct {
	// Title is the page's title, Section the docs section it is in, such as
	// "Using Flockdeck".
	Title   string `json:"title"`
	Section string `json:"section"`
	// Heading is the part's own heading, empty for the text before the first.
	Heading string `json:"heading,omitempty"`
	// URL is the page's address from the site's root, with the heading's
	// anchor.
	URL string `json:"url"`
	// Text is the part's words, without markup, in one line.
	Text string `json:"text"`
}

// part is the text under one heading of a page, before it knows which page
// it is in. level is the heading's level, 2 for a section of the page; the
// text before the first heading has none.
type part struct {
	heading, anchor, text string
	level                 int
}

// indexedLevels are the headings a page is cut into parts at. A deeper
// heading's words go into the part above it.
const indexedLevels = 3

// pageParts cuts a page's Markdown, parsed, into its parts: the text before
// its first heading below the title, then each heading's. The title itself is
// not a part's text, since every entry carries it.
func pageParts(doc ast.Node, src []byte) []part {
	parts := []part{{}}
	var words strings.Builder
	flush := func() {
		parts[len(parts)-1].text = oneLine(words.String())
		words.Reset()
	}
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok {
			if h.Level == 1 {
				continue
			}
			if h.Level <= indexedLevels {
				flush()
				id, _ := h.AttributeString("id")
				anchor, _ := id.([]byte)
				parts = append(parts, part{heading: oneLine(plainWords(h, src)), anchor: string(anchor), level: h.Level})
				continue
			}
		}
		words.WriteString(plainWords(n, src))
		words.WriteString(" ")
	}
	flush()
	if parts[0].text == "" {
		parts = parts[1:]
	}
	return parts
}

// plainWords is the text of n and everything in it, code included, with a
// space between blocks and table cells so their words do not run together.
func plainWords(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			if c.Type() == ast.TypeBlock || c.Kind() == extast.KindTableCell {
				b.WriteString(" ")
			}
			return ast.WalkContinue, nil
		}
		switch t := c.(type) {
		case *ast.Text:
			b.Write(t.Segment.Value(src))
			if t.SoftLineBreak() || t.HardLineBreak() {
				b.WriteString(" ")
			}
		case *ast.String:
			b.Write(t.Value)
		case *ast.AutoLink:
			b.Write(t.Label(src))
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			lines := c.Lines()
			for i := 0; i < lines.Len(); i++ {
				seg := lines.At(i)
				b.Write(seg.Value(src))
				b.WriteString(" ")
			}
			return ast.WalkSkipChildren, nil
		case *ast.RawHTML, *ast.HTMLBlock:
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// oneLine folds every run of white space into one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// searchIndex is the index of every page of every section, in the sidebar's
// order, as the JSON search.js reads. The same pages make the same bytes.
func searchIndex(sections []indexedSection) ([]byte, error) {
	entries := []searchEntry{}
	for _, sec := range sections {
		for _, p := range sec.pages {
			url := "/" + sec.dir + "/" + p.slug + ".html"
			for _, pt := range p.parts {
				e := searchEntry{Title: p.title, Section: sec.title, Heading: pt.heading, URL: url, Text: pt.text}
				if pt.anchor != "" {
					e.URL += "#" + pt.anchor
				}
				entries = append(entries, e)
			}
		}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	// The text is read as data, never put into a page as markup, so there is
	// nothing to gain from escaping <, > and & and four bytes to lose for each.
	enc.SetEscapeHTML(false)
	if err := enc.Encode(entries); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// indexedSection is one section of the docs, as the index needs it.
type indexedSection struct {
	dir, title string
	pages      []docPage
}
