package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/siteout"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// The Releases page and its feed are made from docs/releases, the notes
// written for each release before it is tagged, which the release workflow
// also publishes on GitHub. A release is listed once it is out: its version is
// the one the site is generated for or an earlier one.

// published is one release as the Releases page and the feed show it.
type published struct {
	Version string
	// Date is when the release was tagged.
	Date time.Time
	// Summary is the notes' first paragraph, without markup.
	Summary string
	// Body is the notes, rendered, without their title and with every heading
	// one level down, under the release's own heading.
	Body template.HTML
}

// ID is the release's anchor on the Releases page: v1-0-12 for v1.0.12.
func (p published) ID() string { return strings.ReplaceAll(p.Version, ".", "-") }

// Day is the date as the page says it, 11 December 2026.
func (p published) Day() string { return p.Date.Format("2 January 2006") }

// ISODay is the date as a <time> element gives it to a machine.
func (p published) ISODay() string { return p.Date.Format("2006-01-02") }

// tagDates says when a release was tagged.
type tagDates interface {
	Tagged(version string) (time.Time, error)
}

// gitTags reads the dates from the tags of the repository at dir: a tag's
// commit date, which for the release workflow's tags is when the release was
// cut.
type gitTags struct{ dir string }

func (g gitTags) Tagged(version string) (time.Time, error) {
	out, err := exec.Command("git", "-C", g.dir, "log", "-1", "--format=%cI", "refs/tags/"+version, "--").Output()
	if err != nil {
		return time.Time{}, fmt.Errorf("read the date of %s from git: %w; the notes are dated by their tags, so fetch them (git fetch --tags)", version, err)
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(string(out)))
	if err != nil {
		return time.Time{}, fmt.Errorf("the date of %s: %w", version, err)
	}
	return at.UTC(), nil
}

// notesFile is the name of a stable release's notes: v1.0.12.md. A
// pre-release has none of its own.
var notesFile = regexp.MustCompile(`^v([1-9][0-9]*)\.([0-9]+)\.([0-9]+)\.md$`)

// semver is a version's three numbers, for ordering.
type semver [3]int

func (a semver) less(b semver) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// versionOf reads v1.2.3, or the v1.2.3 of v1.2.3-rc.1, as numbers.
func versionOf(v string) (semver, bool) {
	core, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), "-")
	parts := strings.Split(core, ".")
	var s semver
	if len(parts) != 3 {
		return s, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return s, false
		}
		s[i] = n
	}
	return s, true
}

// loadNotes reads the notes in dir of every stable release up to upTo, the
// release the site is generated for, newest first, each dated by dates. A
// pre-release lists the releases before it. A version is listed only if it
// has notes: a tag that was never published as a release has none, and the
// release that shipped its changes lists them. The notes of a stable upTo have
// to be there: the release workflow refuses a tag without them.
func loadNotes(dir, upTo string, dates tagDates) ([]published, error) {
	limit, ok := versionOf(upTo)
	if !ok {
		return nil, fmt.Errorf("%q is not a release's version", upTo)
	}
	pre := strings.Contains(upTo, "-")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read the release notes: %w", err)
	}
	type found struct {
		v    semver
		name string
	}
	var listed []found
	for _, e := range entries {
		m := notesFile.FindStringSubmatch(e.Name())
		if e.IsDir() || m == nil {
			continue
		}
		v, _ := versionOf(strings.TrimSuffix(e.Name(), ".md"))
		if limit.less(v) || (pre && v == limit) {
			continue
		}
		listed = append(listed, found{v, strings.TrimSuffix(e.Name(), ".md")})
	}
	sort.Slice(listed, func(i, j int) bool { return listed[j].v.less(listed[i].v) })
	if !pre && (len(listed) == 0 || listed[0].v != limit) {
		return nil, fmt.Errorf("%s has no notes: write %s.md in %s", upTo, upTo, dir)
	}
	out := make([]published, 0, len(listed))
	for _, f := range listed {
		src, err := os.ReadFile(filepath.Join(dir, f.name+".md"))
		if err != nil {
			return nil, err
		}
		if err := fitToPublish(siteout.LF(src)); err != nil {
			return nil, fmt.Errorf("%s.md: %w", f.name, err)
		}
		body, summary, err := renderNotes(siteout.LF(src))
		if err != nil {
			return nil, fmt.Errorf("%s.md: %w", f.name, err)
		}
		at, err := dates.Tagged(f.name)
		if err != nil {
			return nil, err
		}
		out = append(out, published{Version: f.name, Date: at, Summary: summary, Body: body})
	}
	return out, nil
}

// caveatHeading is a section of notes that says what a release did not do
// or was not checked for, rather than what it did.
var caveatHeading = regexp.MustCompile(`(?i)^(not tested|untested|known (issues|problems|limitations)|limitations|caveats)$`)

// preOne is a mention of a version before 1.0, or of the product before it:
// v0.9, 0.9.2, Flockdeck 0.9, "the earlier Flockdeck", "the old app", "before
// Flockdeck 1.0". A two-part number alone is a measurement, such as 0.5 s, and
// passes.
var preOne = regexp.MustCompile(`(?i)\bv0\.[0-9]+|\b0\.[0-9]+\.[0-9]+\b|\bflockdeck 0\.[0-9]+|\b(earlier|old|previous) (flockdeck|app)\b|\bbefore (flockdeck )?1\.0\b`)

// fitToPublish refuses notes the Releases page must not show: a section of
// caveats, or a mention of what came before 1.0. The notes are the public
// record of what each release did.
func fitToPublish(src []byte) error {
	doc := notesMD.Parser().Parse(text.NewReader(src))
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok {
			if t := strings.TrimSpace(plainText(h, src)); caveatHeading.MatchString(t) {
				return fmt.Errorf("the section %q lists caveats; say what the release does instead", t)
			}
		}
	}
	if m := preOne.Find(src); m != nil {
		return fmt.Errorf("%q mentions what came before 1.0; the notes describe 1.x only", m)
	}
	return nil
}

// notesMD renders the notes as written: no raw HTML, and no heading ids, as
// every release has a "What changed" of its own.
var notesMD = goldmark.New()

// renderNotes renders a release's notes for a place under the release's own
// <h2>: their title, the "# Flockdeck v1.0.12" line, is left out, and every
// other heading goes one level down. summary is the first paragraph's words.
func renderNotes(src []byte) (body template.HTML, summary string, err error) {
	doc := notesMD.Parser().Parse(text.NewReader(src))
	var drop []ast.Node
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.Heading:
			if n.Level == 1 {
				drop = append(drop, n)
			} else if n.Level < 6 {
				n.Level++
			}
		case *ast.Paragraph:
			if summary == "" {
				summary = strings.Join(strings.Fields(plainText(n, src)), " ")
			}
		}
	}
	for _, n := range drop {
		doc.RemoveChild(doc, n)
	}
	var b bytes.Buffer
	if err := notesMD.Renderer().Render(&b, src, doc); err != nil {
		return "", "", err
	}
	return template.HTML(b.String()), summary, nil
}

// The feed is Atom, at /releases.atom, which nginx serves as
// application/atom+xml.

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
	Href string `xml:"href,attr"`
}

type atomText struct {
	Type string `xml:"type,attr,omitempty"`
	Body string `xml:",chardata"`
}

type atomEntry struct {
	Title     string   `xml:"title"`
	ID        string   `xml:"id"`
	Link      atomLink `xml:"link"`
	Published string   `xml:"published"`
	Updated   string   `xml:"updated"`
	Summary   string   `xml:"summary"`
	Content   atomText `xml:"content"`
}

type atomFeed struct {
	XMLName  xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Title    string      `xml:"title"`
	Subtitle string      `xml:"subtitle"`
	ID       string      `xml:"id"`
	Links    []atomLink  `xml:"link"`
	Updated  string      `xml:"updated"`
	Author   string      `xml:"author>name"`
	Entries  []atomEntry `xml:"entry"`
}

// feedAuthor is who the feed names, as the footer does.
const feedAuthor = "Jim Wright"

// releasesFeed is the Atom feed of notes, for the site at url. Each entry is
// a release, with its notes in full, and links to its place on the Releases
// page. The same notes make the same bytes.
func releasesFeed(url string, notes []published) ([]byte, error) {
	page := url + "/releases.html"
	feed := atomFeed{
		Title:    "Flockdeck releases",
		Subtitle: "What changed in each release of Flockdeck.",
		ID:       page,
		Links: []atomLink{
			{Rel: "self", Type: "application/atom+xml", Href: url + "/releases.atom"},
			{Rel: "alternate", Type: "text/html", Href: page},
		},
		Author: feedAuthor,
	}
	for _, n := range notes {
		at := n.Date.Format(time.RFC3339)
		if feed.Updated == "" || at > feed.Updated {
			feed.Updated = at
		}
		feed.Entries = append(feed.Entries, atomEntry{
			Title:     "Flockdeck " + n.Version,
			ID:        page + "#" + n.ID(),
			Link:      atomLink{Rel: "alternate", Type: "text/html", Href: page + "#" + n.ID()},
			Published: at,
			Updated:   at,
			Summary:   n.Summary,
			Content:   atomText{Type: "html", Body: string(n.Body)},
		})
	}
	var b bytes.Buffer
	b.WriteString(xml.Header)
	enc := xml.NewEncoder(&b)
	enc.Indent("", "  ")
	if err := enc.Encode(feed); err != nil {
		return nil, err
	}
	b.WriteString("\n")
	return b.Bytes(), nil
}
