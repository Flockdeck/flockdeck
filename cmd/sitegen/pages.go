package main

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/jmwri/flockdeck/internal/brand"
	"github.com/jmwri/flockdeck/internal/siteout"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// site is what the pages need to know about where they came from.
type site struct {
	Repo   string
	Module string
	// URL is where the site itself is served, which the install lines have to
	// name in full: they are pasted into a terminal, not followed as links.
	URL string
	// Downloads is where the release archives are published.
	Downloads string
	// Sponsor is where a visitor can sponsor Flockdeck, and Sponsors are
	// those who asked to be named for it, from assets/sponsors.txt.
	Sponsor  string
	Sponsors []sponsor
	// Release is the release the install scripts install and the download
	// section offers.
	Release release
}

// pages are the site's pages: the file each is written to, the template that
// draws it, the Markdown it is rendered from if any, and what a search result
// or a shared link says of it. The home page's path is empty, because its
// address is the site's own.
var pages = []struct {
	Path, Template, Source string
	Title, Description     string
	Social                 string
}{
	{Path: "", Template: "index.html.tmpl",
		Title:       "Flockdeck | An IDE for Claude Code, a git worktree for each session",
		Description: "Flockdeck is an IDE for Claude Code that gives each session its own git worktree, so parallel sessions don't overwrite each other's files. Free, with its source available, for Windows, macOS and Linux. An optional hosted relay lets you use your own Flockdeck from your phone.",
		Social:      "Run several Claude Code sessions in one repo, a git worktree for each, and use them from your phone."},
	{Path: "how-it-works.html", Template: "doc.html.tmpl", Source: "how-it-works.md",
		Title:       "How it works | Flockdeck",
		Description: "From a folder of repositories to merged branches: start Claude Code sessions in their own worktrees, answer them from the desktop or your phone, review each branch and merge it.",
		Social:      "Start sessions in their own worktrees, answer them from your phone, review and merge each branch."},
	{Path: "trust.html", Template: "doc.html.tmpl", Source: "trust.md",
		Title:       "Trust & privacy | Flockdeck",
		Description: "What Flockdeck collects, what the relay sees, and how the browser client is delivered.",
		Social:      "Nothing to opt out of: what Flockdeck collects, what it doesn't, and how that compares."},
	{Path: "security.html", Template: "doc.html.tmpl", Source: "security.md",
		Title:       "Security | Flockdeck",
		Description: "How Flockdeck keeps work safe: sessions on your own computer in their own worktrees, pairing with a safety code, Owner and Watch roles, end-to-end encryption through the relay, and signed updates.",
		Social:      "Sessions on your computer, pairing with a 40-digit code, end-to-end encryption through the relay, signed updates."},
	{Path: "privacy.html", Template: "doc.html.tmpl", Source: "privacy.md",
		Title:       "Privacy policy | Flockdeck",
		Description: "What personal data Flockdeck, the Flockdeck relay and this website involve, who else is involved, and your rights over it."},
	{Path: "terms.html", Template: "doc.html.tmpl", Source: "terms.md",
		Title:       "Terms of service | Flockdeck",
		Description: "The terms for using the shared Flockdeck relay at remote.flockdeck.ai, and this website."},
	{Path: "refunds.html", Template: "doc.html.tmpl", Source: "refunds.md",
		Title:       "Refund policy | Flockdeck",
		Description: "When the Flockdeck relay subscription can be refunded, how to cancel it, and how to ask."},
	{Path: "releases.html", Template: "releases.html.tmpl",
		Title:       "Releases | Flockdeck",
		Description: "What changed in each release of Flockdeck, newest first, with a feed to follow new ones."},
	{Path: "licences.html", Template: "licences.html.tmpl",
		Title:       "Licences | Flockdeck",
		Description: "Flockdeck's licence, and every third-party component in Flockdeck, the relay and the relay's web pages, each with its licence in full."},
}

// page is what a page's template is given: where the site came from, and
// which page it is drawing.
type page struct {
	site
	// Path is the file the page is written to, and what its address ends
	// in; empty for the home page.
	Path        string
	Title       string
	Description string
	// Social is what a link shared somewhere says of the page, where that is
	// shorter than the description.
	Social string
	// Body is the page's Markdown, rendered, and Contents its sections.
	Body     template.HTML
	Contents []heading
	Licences *licences
}

// Canonical is the page's own address.
func (p page) Canonical() string { return p.URL + "/" + p.Path }

// Home is what a link to a section of the home page starts with: nothing on
// the home page itself, and the home page's address from any other.
func (p page) Home() string {
	if p.Path == "" {
		return ""
	}
	return "./"
}

// Summary is what a shared link says of the page.
func (p page) Summary() string {
	if p.Social != "" {
		return p.Social
	}
	return p.Description
}

// heading is a section of a long page, as its contents list it.
type heading struct{ ID, Text string }

// render fills every page in, by the name of the file it is written to.
//
// mark is a function rather than a field because the wordmark is markup, and
// passing it as data would mean either escaping it into visible angle brackets
// or handing the template an unescaped string and hoping. A function returning
// template.HTML says once, here, that this particular markup is ours.
//
// asset is the name a file is served under, which for most of them carries
// its content's fingerprint (see fingerprint). A page asks for "site.css" and
// is given "site.3f9c2a1b7e.css"; asking for a file that has no fingerprinted
// name fails the build, rather than linking a file that is not there.
func render(s site, names map[string]string) (map[string][]byte, error) {
	layout, err := template.New("layout").Funcs(template.FuncMap{
		"mark": func() template.HTML { return brand.Wordmark },
		"asset": func(name string) (string, error) {
			if hashed, ok := names[name]; ok {
				return hashed, nil
			}
			return "", fmt.Errorf("%s has no fingerprinted name: it is not one of the site's assets, or it is served under its own name", name)
		},
	}).ParseFS(assets, "assets/layout.html.tmpl")
	if err != nil {
		return nil, fmt.Errorf("parse the layout: %w", err)
	}

	out := map[string][]byte{}
	for _, p := range pages {
		name := p.Path
		if name == "" {
			name = "index.html"
		}
		t, err := layout.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := t.ParseFS(assets, "assets/"+p.Template); err != nil {
			return nil, fmt.Errorf("parse %s: %w", p.Template, err)
		}
		data := page{site: s, Path: p.Path, Title: p.Title, Description: p.Description, Social: p.Social}
		if p.Source != "" {
			if data.Body, data.Contents, err = prose(p.Source); err != nil {
				return nil, err
			}
		}
		if p.Template == "releases.html.tmpl" {
			for _, n := range s.Release.Notes {
				data.Contents = append(data.Contents, heading{ID: n.ID(), Text: n.Version})
			}
		}
		if p.Template == "licences.html.tmpl" {
			if data.Licences, err = loadLicences(); err != nil {
				return nil, err
			}
			data.Contents = licenceSections
		}
		var b bytes.Buffer
		if err := t.ExecuteTemplate(&b, p.Template, data); err != nil {
			return nil, fmt.Errorf("render %s: %w", name, err)
		}
		out[name] = b.Bytes()
	}
	return out, nil
}

// proseMD renders the privacy policy and the terms. Every heading is given an
// id, so that any section can be linked to: the privacy policy's #cookies is
// the site's cookie notice, and needs no banner, the site setting no cookies.
var proseMD = goldmark.New(goldmark.WithParserOptions(parser.WithAutoHeadingID()))

// prose renders a Markdown page, and lists its sections for the contents.
func prose(name string) (template.HTML, []heading, error) {
	src, err := assets.ReadFile("assets/" + name)
	if err != nil {
		return "", nil, err
	}
	src = siteout.LF(src)
	doc := proseMD.Parser().Parse(text.NewReader(src))
	var contents []heading
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok || h.Level != 2 {
			continue
		}
		id, _ := h.AttributeString("id")
		b, _ := id.([]byte)
		contents = append(contents, heading{ID: string(b), Text: plainText(h, src)})
	}
	var b bytes.Buffer
	if err := proseMD.Renderer().Render(&b, src, doc); err != nil {
		return "", nil, fmt.Errorf("render %s: %w", name, err)
	}
	return template.HTML(b.String()), contents, nil
}

// plainText is the words of a heading, without its markup.
func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			b.Write(t.Segment.Value(src))
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}
