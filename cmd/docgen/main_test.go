package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/jmwri/flockdeck/internal/siteout"
)

// testVersion is the release the tests generate the pages with.
const testVersion = "v1.0.12"

// writeSection writes a section's Markdown into a temporary folder, a page
// for each slug in order, each page's text made by page, and returns the
// folder.
func writeSection(t *testing.T, order []string, page func(slug string) string) string {
	t.Helper()
	dir := t.TempDir()
	for _, slug := range order {
		if err := os.WriteFile(filepath.Join(dir, slug+".md"), []byte(page(slug)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// plainSection is writeSection with a title and one line of text a page.
func plainSection(t *testing.T, order []string) string {
	return writeSection(t, order, func(slug string) string { return "# " + slug + "\n\nText.\n" })
}

// An underscore inside a name is kept in a summary, and emphasis marks are not.
func TestPlainMarkdownKeepsUnderscoresInNames(t *testing.T) {
	for in, want := range map[string]string{
		"Set `RELAY_PUBLIC_URL` and `RELAY_DATA_DIR` before first start.": "Set RELAY_PUBLIC_URL and RELAY_DATA_DIR before first start.",
		"This is _very_ **bold** and *plain*.":                            "This is very bold and plain.",
		"See [the guide](/x_y) for more.":                                 "See the guide for more.",
	} {
		if got := plainMarkdown(in); got != want {
			t.Errorf("plainMarkdown(%q) = %q, want %q", in, got, want)
		}
	}
}

// A page a run did not write is removed from the section folders, and nothing
// else in the output is.
func TestRemoveStalePages(t *testing.T) {
	out := t.TempDir()
	for _, f := range []string{"ide/panes.html", "ide/layout.html", "self-hosting/old.html", "index.html", "ide/keep.txt"} {
		if err := siteout.Write(out, f, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	written := map[string][]byte{"ide/layout.html": nil, "index.html": nil}
	if err := removeStalePages(out, written); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]bool{"ide/panes.html": false, "self-hosting/old.html": false, "ide/layout.html": true, "index.html": true, "ide/keep.txt": true} {
		_, err := os.Stat(filepath.Join(out, f))
		if (err == nil) != want {
			t.Errorf("%s present = %v, want %v", f, err == nil, want)
		}
	}
	if err := removeStalePages(t.TempDir(), written); err != nil {
		t.Errorf("an output with no section folders: %v", err)
	}
}

// A section reads its pages in the listed order, skips README.md, and points
// a link written as page.md at page.html.
func TestLoadSection(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"README.md": "# Not a page\n",
		"one.md":    "# One\n\nSee [two](two.md) and [its part](two.md#part), not [elsewhere](other.md).\n",
		"two.md":    "# Two\n\n## Part\n\nText.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pages, err := loadSection(dir, "testOrder", []string{"two", "one"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0].slug != "two" || pages[1].slug != "one" {
		t.Fatalf("pages = %+v, want two then one", pages)
	}
	for _, want := range []string{`href="two.html"`, `href="two.html#part"`, `href="other.md"`} {
		if !bytes.Contains([]byte(pages[1].html), []byte(want)) {
			t.Errorf("one.html has no %s:\n%s", want, pages[1].html)
		}
	}

	if _, err := loadSection(dir, "testOrder", []string{"two"}); err == nil {
		t.Error("a page missing from the order: no error")
	}
	if _, err := loadSection(dir, "testOrder", []string{"one", "two", "three"}); err == nil {
		t.Error("an order naming a missing page: no error")
	}
}

// The IDE pages are listed in ideOrder, and only those.
func TestIDEPagesAreAllListed(t *testing.T) {
	if len(ideOrder) == 0 || contains(ideOrder, "README") {
		t.Errorf("ideOrder = %v", ideOrder)
	}
}

// A run writes "Using Flockdeck" first, then self-hosting, links both from
// the home page and every sidebar, and deletes the old desktop app's pages.
// Without the Using Flockdeck pages it writes nothing.
func TestRun(t *testing.T) {
	self, ide := plainSection(t, selfHostOrder), plainSection(t, ideOrder)

	out := t.TempDir()
	if err := run(out, self, ide, defaultURL, defaultRepo, testVersion); err != nil {
		t.Fatal(err)
	}
	home, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	ideAt, selfAt := bytes.Index(home, []byte(`href="/ide/install.html"`)), bytes.Index(home, []byte(`href="/self-hosting/overview.html"`))
	if ideAt < 0 || selfAt < 0 || ideAt > selfAt {
		t.Error("the home page does not link Using Flockdeck first, then self-hosting")
	}
	page, err := os.ReadFile(filepath.Join(out, "self-hosting", "overview.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(page, []byte(`ide/install.html`)) || !bytes.Contains(page, []byte(ideTitle)) {
		t.Error("a self-hosting page's sidebar does not link the Using Flockdeck pages")
	}

	// Each page links the next one in its section, and the one before it, so a
	// reader at the foot of a page can go on without the sidebar.
	first, err := os.ReadFile(filepath.Join(out, "ide", ideOrder[0]+".html"))
	if err != nil {
		t.Fatal(err)
	}
	next := `<a class="next" href="/ide/` + ideOrder[1] + `.html">`
	if !bytes.Contains(first, []byte(next)) || bytes.Contains(first, []byte(`class="prev"`)) {
		t.Errorf("the first Using Flockdeck page does not link only the next page, %s", next)
	}
	last, err := os.ReadFile(filepath.Join(out, "self-hosting", selfHostOrder[len(selfHostOrder)-1]+".html"))
	if err != nil {
		t.Fatal(err)
	}
	prev := `<a class="prev" href="/self-hosting/` + selfHostOrder[len(selfHostOrder)-2] + `.html">`
	if !bytes.Contains(last, []byte(prev)) || bytes.Contains(last, []byte(`class="next"`)) {
		t.Errorf("the last self-hosting page does not link only the page before it, %s", prev)
	}

	if err := run(t.TempDir(), self, filepath.Join(out, "no-such-dir"), defaultURL, defaultRepo, testVersion); err == nil {
		t.Error("a run with no Using Flockdeck pages: no error")
	}
}

// The stylesheet and the fonts are served under fingerprinted names, which
// nginx keeps for a year, so a changed file has to have a new name: the
// pages link the stylesheet and the preloaded font by theirs, and the
// stylesheet the fonts by theirs. A run removes the earlier copies, by their
// plain names or older fingerprints, and every copy of the retired search
// script, and nothing else.
func TestRunFingerprintsTheAssets(t *testing.T) {
	out := t.TempDir()
	stale := []string{"docs.css", "docs.0123456789.css", "fonts/ibm-plex-sans.woff2", "fonts/jetbrains-mono.abcdef0123.woff2", "search.0123456789.js"}
	for _, name := range append([]string{"CNAME", "fonts/other.woff2"}, stale...) {
		if err := siteout.Write(out, name, []byte("old")); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(out, plainSection(t, selfHostOrder), plainSection(t, ideOrder), defaultURL, defaultRepo, testVersion); err != nil {
		t.Fatal(err)
	}

	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	fingerprinted := regexp.MustCompile(`\.[0-9a-f]{10}(\.\w+)$`)
	linked := regexp.MustCompile(`(?:href="|url\(")/((?:fonts/)?[\w-]+\.[0-9a-f]{10}\.(?:css|woff2))`)
	for _, page := range []string{"index.html", "ide/" + ideOrder[0] + ".html"} {
		refs := linked.FindAllStringSubmatch(read(page), -1)
		if len(refs) != 2 {
			t.Fatalf("%s links %d fingerprinted files, want the stylesheet and the font it preloads", page, len(refs))
		}
		for _, m := range refs {
			body := read(m[1])
			plain := fingerprinted.ReplaceAllString(m[1], "$1")
			if got := siteout.Fingerprint(plain, []byte(body)); got != m[1] {
				t.Errorf("%s is linked as %s, but its content is fingerprinted %s", plain, m[1], got)
			}
		}
	}
	css := read(regexp.MustCompile(`href="/(docs\.[0-9a-f]{10}\.css)"`).FindStringSubmatch(read("index.html"))[1])
	if fonts := linked.FindAllStringSubmatch(css, -1); len(fonts) != 2 {
		t.Errorf("the stylesheet names %d fingerprinted fonts, want 2", len(fonts))
	}
	for _, name := range stale {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(name))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the earlier copy %s is still there", name)
		}
	}
	for _, name := range []string{"CNAME", "fonts/other.woff2", "fonts/OFL-IBMPlexSans.txt", "favicon.ico"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
