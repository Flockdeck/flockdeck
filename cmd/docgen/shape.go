package main

import (
	"regexp"
	"strings"
)

// The shape a page's rendered Markdown is given before it goes into the page
// template: a contents list for a long page, and a Copy button for each code
// block. Both are written here, when the site is generated, so a reader gets
// them without the page building them as it loads.

// A page is long, and opens with a list of its sections under "On this page",
// when it has at least longWords words in at least minSections sections. A
// short page with a few headings reads faster without one.
const (
	longWords   = 800
	minSections = 3
)

// heading is one section of a page, as its contents list links it.
type heading struct{ ID, Text string }

// pageContents lists a long page's sections, its second-level headings, from
// its parts; a short page has none.
func pageContents(parts []part) []heading {
	words := 0
	var out []heading
	for _, p := range parts {
		words += len(strings.Fields(p.text))
		if p.level == 2 && p.anchor != "" {
			out = append(out, heading{ID: p.anchor, Text: p.heading})
		}
	}
	if words < longWords || len(out) < minSections {
		return nil
	}
	return out
}

// ledeEnd and titleEnd match a page's opening: up to the end of its lede
// paragraph, or up to the end of its title where it has no lede.
var (
	ledeEnd  = regexp.MustCompile(`(?s)^.*?<p class="doc-lede">.*?</p>\n?`)
	titleEnd = regexp.MustCompile(`(?s)^.*?</h1>\n?`)
)

// splitOpening cuts a page's HTML after its opening, where its contents list
// goes. A page with no title is all rest.
func splitOpening(html string) (opening, rest string) {
	for _, end := range []*regexp.Regexp{ledeEnd, titleEnd} {
		if loc := end.FindStringIndex(html); loc != nil {
			return html[:loc[1]], html[loc[1]:]
		}
	}
	return "", html
}

// preBlock is a code block as goldmark renders it.
var preBlock = regexp.MustCompile(`(?s)<pre>(.*?)</pre>`)

// withCopyButtons puts each code block in a box with a Copy button. The
// button is hidden until docs.js shows it: without the script it could do
// nothing.
func withCopyButtons(html string) string {
	return preBlock.ReplaceAllString(html, `<div class="code"><pre>${1}</pre><button type="button" class="copy" aria-live="polite" hidden>Copy</button></div>`)
}
