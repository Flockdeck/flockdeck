// Command docgen writes docs.flockdeck.ai from two sections of Markdown kept
// in the docs repository: "Using Flockdeck", under content/ide, and
// "Self-hosting", under content/self-hosting. It only reads those folders.
//
// Usage, from a checkout of this repository, beside a checkout of
// github.com/Flockdeck/flockdeck-docs:
//
//	go run ./cmd/docgen -out ../flockdeck-docs
package main

import (
	"bytes"
	"embed"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

//go:embed assets/*.tmpl assets/docs.css assets/favicon.svg assets/favicon.ico assets/apple-touch-icon.png assets/fonts
var assets embed.FS

const (
	defaultURL  = "https://docs.flockdeck.ai"
	defaultRepo = "https://github.com/Flockdeck/flockdeck-docs"
)

// selfHostOrder is the order of the self-hosting pages in the sidebar. The
// file system's order is alphabetical, which is not the order to read them in.
var selfHostOrder = []string{
	"overview",
	"requirements",
	"deploying-the-relay",
	"configuration",
	"storage-and-data",
	"admin-and-invites",
	"connecting-desktops",
	"security-and-privacy",
	"upgrading",
	"troubleshooting",
}

// ideOrder is the same list for the IDE pages under content/ide. That
// directory's README.md is for readers of the repository and is not a page.
var ideOrder = []string{
	"install",
	"first-run",
	"headless",
	"pairing",
	"phone",
	"editor",
	"review",
	"language-servers",
	"keys",
	"settings",
	"security",
	"troubleshooting",
	"release-notes",
}

// The section titles, shown in the sidebar and above each page's title.
const (
	ideTitle      = "Using Flockdeck"
	selfHostTitle = "Self-hosting"
)

// sectionDirs are the output folders whose stale pages a run removes. "app"
// held the earlier desktop app's pages; it is listed so that a run deletes
// them.
var sectionDirs = []string{"ide", "self-hosting", "app"}

func main() {
	out := flag.String("out", "", "`directory` to write the docs site into (a checkout of flockdeck-docs)")
	content := flag.String("content", "", "`directory` the self-hosting Markdown lives in (default: <out>/content/self-hosting)")
	ideContent := flag.String("ide-content", "", "`directory` the \"Using Flockdeck\" Markdown lives in (default: <out>/content/ide)")
	url := flag.String("url", defaultURL, "`address` the site is served from")
	repo := flag.String("repo", defaultRepo, "`url` of this docs repository")
	flag.Parse()

	if *out == "" {
		fmt.Fprintln(os.Stderr, "docgen: -out is required")
		os.Exit(1)
	}
	if *content == "" {
		*content = filepath.Join(*out, "content", "self-hosting")
	}
	if *ideContent == "" {
		*ideContent = filepath.Join(*out, "content", "ide")
	}
	if err := run(*out, *content, *ideContent, *url, *repo); err != nil {
		fmt.Fprintln(os.Stderr, "docgen:", err)
		os.Exit(1)
	}
}

// navItem is one entry in the sidebar and on the home page.
type navItem struct {
	Href, Title string
}

// navSection is one group of the sidebar: "Using Flockdeck" or "Self-hosting".
type navSection struct {
	Title string
	Items []navItem
}

// site is what the pages need to know about where they are served.
type site struct {
	URL, Repo string
}

// page is what a page's template is given.
type page struct {
	site
	Nav         []navSection
	Active      string // the sidebar href this page matches, e.g. "ide/install.html"
	Section     string // the section's title, shown above the page's title
	Title       string
	Description string
	Body        template.HTML
}

func (p page) Canonical() string { return p.URL + "/" + p.Active }

func run(out, contentDir, ideDir, url, repo string) error {
	idePages, err := loadSection(ideDir, "ideOrder", ideOrder)
	if err != nil {
		return fmt.Errorf("load the Using Flockdeck pages: %w", err)
	}
	selfPages, err := loadSelfHosting(contentDir)
	if err != nil {
		return fmt.Errorf("load self-hosting pages: %w", err)
	}

	sections := []struct {
		dir   string
		title string
		pages []docPage
	}{
		{"ide", ideTitle, idePages},
		{"self-hosting", selfHostTitle, selfPages},
	}
	var nav []navSection
	for _, sec := range sections {
		nav = append(nav, navSection{Title: sec.title, Items: navItems(sec.dir, sec.pages)})
	}
	s := site{URL: strings.TrimRight(url, "/"), Repo: strings.TrimRight(repo, "/")}

	layout, err := template.New("layout").Funcs(template.FuncMap{"mark": func() template.HTML { return wordmark }}).
		ParseFS(assets, "assets/layout.html.tmpl")
	if err != nil {
		return fmt.Errorf("parse the layout: %w", err)
	}

	files := map[string][]byte{}

	// The page sections, each rendered with the same page template.
	for _, sec := range sections {
		for _, p := range sec.pages {
			href := sec.dir + "/" + p.slug + ".html"
			body, err := render(layout, "page.html.tmpl", page{
				site: s, Nav: nav, Active: href, Section: sec.title,
				Title:       p.title + " | Flockdeck docs",
				Description: p.summary,
				Body:        template.HTML(p.html),
			})
			if err != nil {
				return fmt.Errorf("render %s: %w", href, err)
			}
			files[href] = body
		}
	}

	home, err := render(layout, "home.html.tmpl", page{
		site: s, Nav: nav, Active: "",
		Title:       "Flockdeck docs",
		Description: "How to install and use Flockdeck, an IDE for Claude Code that gives each session its own git worktree, and how its relay runs on your own infrastructure (Flockdeck Enterprise, coming soon).",
	})
	if err != nil {
		return fmt.Errorf("render the home page: %w", err)
	}
	files["index.html"] = home

	css, err := assets.ReadFile("assets/docs.css")
	if err != nil {
		return err
	}
	files["docs.css"] = css

	binary := map[string][]byte{}
	for _, name := range []string{"favicon.svg", "favicon.ico", "apple-touch-icon.png"} {
		body, err := assets.ReadFile("assets/" + name)
		if err != nil {
			return err
		}
		binary[name] = body
	}
	fonts, err := assets.ReadDir("assets/fonts")
	if err != nil {
		return err
	}
	for _, e := range fonts {
		body, err := assets.ReadFile("assets/fonts/" + e.Name())
		if err != nil {
			return err
		}
		if strings.HasSuffix(e.Name(), ".txt") {
			files["fonts/"+e.Name()] = body
		} else {
			binary["fonts/"+e.Name()] = body
		}
	}

	if err := os.MkdirAll(out, 0o755); err != nil {
		return fmt.Errorf("create the output directory: %w", err)
	}
	for name, body := range files {
		if err := write(out, name, lf(body)); err != nil {
			return err
		}
	}
	for name, body := range binary {
		if err := write(out, name, body); err != nil {
			return err
		}
	}
	if err := removeStalePages(out, files); err != nil {
		return err
	}

	fmt.Printf("wrote the docs site to %s: %d Using Flockdeck pages, %d self-hosting pages\n", out, len(idePages), len(selfPages))
	return nil
}

// removeStalePages deletes the .html pages in the section folders that this
// run did not write, so a page that was renamed or removed stops being
// served. Nothing outside those folders is touched.
func removeStalePages(out string, written map[string][]byte) error {
	for _, dir := range sectionDirs {
		entries, err := os.ReadDir(filepath.Join(out, dir))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", dir, err)
		}
		for _, e := range entries {
			name := dir + "/" + e.Name()
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".html") {
				continue
			}
			if _, ok := written[name]; ok {
				continue
			}
			if err := os.Remove(filepath.Join(out, dir, e.Name())); err != nil {
				return fmt.Errorf("remove the stale page %s: %w", name, err)
			}
		}
	}
	return nil
}

func write(out, name string, body []byte) error {
	path := filepath.Join(out, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create the folder for %s: %w", name, err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

func navItems(dir string, pages []docPage) []navItem {
	out := make([]navItem, len(pages))
	for i, p := range pages {
		out[i] = navItem{Href: dir + "/" + p.slug + ".html", Title: p.title}
	}
	return out
}

func render(layout *template.Template, name string, data page) ([]byte, error) {
	t, err := layout.Clone()
	if err != nil {
		return nil, err
	}
	if _, err := t.ParseFS(assets, "assets/"+name); err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, name, data); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// docPage is one page, in the shape the templates need: a slug for its address, a title for the nav and
// <title>, a one-line summary for its meta description, and its body already
// rendered to HTML.
type docPage struct {
	slug, title, summary, html string
}

// pageMD renders every page: plain Markdown, with tables and fenced code blocks.
var pageMD = goldmark.New(
	goldmark.WithExtensions(extension.Table),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
)

// loadSelfHosting reads every page in selfHostOrder from dir.
func loadSelfHosting(dir string) ([]docPage, error) {
	return loadSection(dir, "selfHostOrder", selfHostOrder)
}

// loadSection reads every page in order from dir; listName is the order's
// name, for errors. A page listed there with no file behind it is an error
// rather than a silently thin contents list; a file in dir not listed there
// is the same, so a page cannot be added and forgotten by the nav that is
// supposed to reach it. README.md is skipped: it describes the directory to
// someone reading the repository. A link from one page to another written
// as page.md, as it reads on GitHub, is pointed at page.html.
func loadSection(dir, listName string, order []string) ([]docPage, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	present := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && e.Name() != "README.md" {
			present[strings.TrimSuffix(e.Name(), ".md")] = true
		}
	}
	for slug := range present {
		if !contains(order, slug) {
			return nil, fmt.Errorf("%s.md is in %s but not in %s", slug, dir, listName)
		}
	}
	links := mdPageLinks(order)
	out := make([]docPage, 0, len(order))
	for _, slug := range order {
		if !present[slug] {
			return nil, fmt.Errorf("%s names %s but %s/%s.md does not exist", listName, slug, dir, slug)
		}
		src, err := os.ReadFile(filepath.Join(dir, slug+".md"))
		if err != nil {
			return nil, err
		}
		title, summary := titleAndSummary(string(src))
		if title == "" {
			return nil, fmt.Errorf("%s.md: no top-level heading", slug)
		}
		var b bytes.Buffer
		if err := pageMD.Convert(lf(src), &b); err != nil {
			return nil, fmt.Errorf("render %s.md: %w", slug, err)
		}
		html := links.ReplaceAllString(b.String(), `href="$1.html$2"`)
		out = append(out, docPage{slug: slug, title: title, summary: summary, html: ledeParagraph(html)})
	}
	return out, nil
}

// mdPageLinks matches a link to one of a section's own pages by its Markdown
// file name, with or without a #fragment.
func mdPageLinks(order []string) *regexp.Regexp {
	slugs := make([]string, len(order))
	for i, s := range order {
		slugs[i] = regexp.QuoteMeta(s)
	}
	return regexp.MustCompile(`href="(` + strings.Join(slugs, "|") + `)\.md(#[^"]*)?"`)
}

func contains(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}

// titleAndSummary reads a page's own first heading and first paragraph, so
// every page's nav title and meta description come from the page itself.
func titleAndSummary(src string) (string, string) {
	var title string
	var summary []string
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if title == "" {
			if strings.HasPrefix(trimmed, "# ") {
				title = strings.TrimSpace(trimmed[2:])
			}
			continue
		}
		if trimmed == "" {
			if len(summary) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "|") ||
			strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			break
		}
		summary = append(summary, trimmed)
	}
	return title, plainMarkdown(strings.Join(summary, " "))
}

var mdEmphasis = regexp.MustCompile("[`*]")

// mdUnderscore matches an underscore at the edge of a word, which is how
// emphasis is written; one inside a word, as in RELAY_PUBLIC_URL, is part of
// the name.
var mdUnderscore = regexp.MustCompile(`(^|\W)_+|_+(\W|$)`)
var mdLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

// plainMarkdown strips the handful of inline marks a summary line might
// carry, so a meta description doesn't show literal asterisks or backticks.
func plainMarkdown(s string) string {
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdEmphasis.ReplaceAllString(s, "")
	return mdUnderscore.ReplaceAllString(s, "$1$2")
}

// ledeAfterH1 matches the first paragraph right after a page's top heading,
// however goldmark happens to have spaced the two tags.
var ledeAfterH1 = regexp.MustCompile(`(?s)(</h1>\s*)<p>`)

// ledeParagraph marks the paragraph right after a page's <h1> so the
// stylesheet can set it in the lede size, the way flockdeck-site's doc pages
// do for the privacy policy and the terms. A page with no such paragraph
// right after its heading is left as it is.
func ledeParagraph(htmlText string) string {
	return ledeAfterH1.ReplaceAllString(htmlText, `${1}<p class="doc-lede">`)
}

// wordmark is the mark at 20px, the same geometry as flockdeck-site's.
const wordmark template.HTML = `<svg viewBox="0 0 32 32" width="20" height="20" aria-hidden="true">` +
	`<circle fill="#93A1A9" cx="9" cy="5.5" r="3.3"/>` +
	`<circle fill="#93A1A9" cx="16" cy="10.75" r="3.3"/>` +
	`<circle fill="#93A1A9" cx="16" cy="21.25" r="3.3"/>` +
	`<circle fill="#93A1A9" cx="9" cy="26.5" r="3.3"/>` +
	`<circle fill="#4FD1DB" cx="23" cy="16" r="3.3"/>` +
	`</svg>`

// lf is text with Windows line endings made plain ones, so the site is the
// same bytes whichever machine generates it.
func lf(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }
