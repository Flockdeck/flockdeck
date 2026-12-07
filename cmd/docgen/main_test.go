package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The favicon is the application's own icon, copied rather than drawn again
// (see cmd/sitegen's TestFaviconIsTheAppIcon, which this mirrors), so the
// two must stay the same picture. Line endings are set aside: a Windows
// checkout holds either file with CRLF.
func TestFaviconIsTheAppIcon(t *testing.T) {
	icon, err := assets.ReadFile("assets/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	app, err := os.ReadFile(filepath.Join("..", "..", "ui", "src", "icon.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if string(lf(icon)) != string(lf(app)) {
		t.Error("cmd/docgen/assets/favicon.svg differs from ui/src/icon.svg; copy the app's icon over it")
	}

	iconICO, err := assets.ReadFile("assets/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	ico, err := os.ReadFile(filepath.Join("..", "..", "ui", "src", "icon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(iconICO, ico) {
		t.Error("cmd/docgen/assets/favicon.ico differs from ui/src/icon.ico; copy the app's icon over it")
	}

	touchIcon, err := assets.ReadFile("assets/apple-touch-icon.png")
	if err != nil {
		t.Fatal(err)
	}
	touch, err := os.ReadFile(filepath.Join("..", "..", "ui", "src", "icon-180.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(touchIcon, touch) {
		t.Error("cmd/docgen/assets/apple-touch-icon.png differs from ui/src/icon-180.png; copy the app's icon over it")
	}
}

// rootBlock is a style sheet's first bare :root rule, selector to closing
// brace: where both sites keep every colour, radius, font stack and duration.
var rootBlock = regexp.MustCompile(`(?m)^:root \{\n(?:[^}]*\n)?\}`)

// docs.css and flockdeck.ai's site.css are two files, because the two sites
// are built and deployed apart, and they were hand copies of each other with
// nothing to say when one was changed alone. Their tokens are the design's
// (design/tokens.css), under the same names in both, so the :root block that
// holds them is kept the same in both, character for character: a colour
// changed in one and not the other fails here.
func TestTheDocsAndTheSiteShareOneRootBlock(t *testing.T) {
	docs, err := assets.ReadFile("assets/docs.css")
	if err != nil {
		t.Fatal(err)
	}
	site, err := os.ReadFile(filepath.Join("..", "sitegen", "assets", "site.css"))
	if err != nil {
		t.Fatal(err)
	}
	docsRoot := rootBlock.Find(lf(docs))
	siteRoot := rootBlock.Find(lf(site))
	if docsRoot == nil {
		t.Fatal("cmd/docgen/assets/docs.css has no :root block")
	}
	if siteRoot == nil {
		t.Fatal("cmd/sitegen/assets/site.css has no :root block")
	}
	if !bytes.Contains(docsRoot, []byte("--surface:")) || !bytes.Contains(docsRoot, []byte("--mono:")) {
		t.Fatalf("the :root block found in docs.css is not the one that holds the tokens:\n%s", docsRoot)
	}
	if !bytes.Equal(docsRoot, siteRoot) {
		t.Errorf("the :root blocks of cmd/docgen/assets/docs.css and cmd/sitegen/assets/site.css differ; change both together\ndocs.css:\n%s\nsite.css:\n%s", docsRoot, siteRoot)
	}
	// One block each, so a second :root further down cannot quietly override
	// what the shared one says.
	for name, css := range map[string][]byte{"docs.css": docs, "site.css": site} {
		if n := len(regexp.MustCompile(`(?m)^\s*:root\b`).FindAll(css, -1)); n != 1 {
			t.Errorf("%s has %d :root rules; the tokens belong in the one shared block", name, n)
		}
	}
}

// The two sites serve the same fonts, and each generator embeds its own copy
// because a Go embed cannot reach outside its package. The copies are kept
// the same file for file, licences included, so the docs cannot go on serving
// a typeface the site has dropped.
func TestTheDocsAndTheSiteShipTheSameFonts(t *testing.T) {
	siteDir := filepath.Join("..", "sitegen", "assets", "fonts")
	siteFonts, err := os.ReadDir(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	docsFonts, err := assets.ReadDir("assets/fonts")
	if err != nil {
		t.Fatal(err)
	}
	inDocs := map[string]bool{}
	for _, e := range docsFonts {
		inDocs[e.Name()] = true
	}
	if len(siteFonts) < 4 {
		t.Errorf("cmd/sitegen/assets/fonts holds %d files; it should hold two fonts and their two licences", len(siteFonts))
	}
	for _, e := range siteFonts {
		if !inDocs[e.Name()] {
			t.Errorf("cmd/sitegen/assets/fonts/%s is not in cmd/docgen/assets/fonts", e.Name())
			continue
		}
		delete(inDocs, e.Name())
		want, err := os.ReadFile(filepath.Join(siteDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got, err := assets.ReadFile("assets/fonts/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		// A licence is text, which a Windows checkout may hold with CRLF;
		// a font is not, and must be the same bytes.
		if filepath.Ext(e.Name()) == ".txt" {
			want, got = lf(want), lf(got)
		}
		if !bytes.Equal(want, got) {
			t.Errorf("fonts/%s differs between cmd/sitegen/assets and cmd/docgen/assets; copy one over the other", e.Name())
		}
	}
	for name := range inDocs {
		t.Errorf("cmd/docgen/assets/fonts/%s is not in cmd/sitegen/assets/fonts", name)
	}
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
	for _, f := range []string{"app/panes.html", "app/layout.html", "self-hosting/old.html", "ide/old.html", "index.html", "app/keep.txt"} {
		if err := write(out, f, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	written := map[string][]byte{"app/layout.html": nil, "index.html": nil}
	if err := removeStalePages(out, written); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]bool{"app/panes.html": false, "self-hosting/old.html": false, "ide/old.html": false, "app/layout.html": true, "index.html": true, "app/keep.txt": true} {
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

// A run with no content/ide writes the two sections it always did, and one
// with it adds the IDE section to the nav and the home page.
func TestRunWithAndWithoutIDEPages(t *testing.T) {
	self := t.TempDir()
	for _, slug := range selfHostOrder {
		if err := os.WriteFile(filepath.Join(self, slug+".md"), []byte("# "+slug+"\n\nText.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out := t.TempDir()
	if err := run(out, self, filepath.Join(out, "no-such-dir"), defaultURL, defaultRepo); err != nil {
		t.Fatal(err)
	}
	home, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(home, []byte(ideTitle)) {
		t.Error("the home page names the IDE section with no IDE pages")
	}
	if _, err := os.Stat(filepath.Join(out, "ide")); err == nil {
		t.Error("an ide folder was written with no IDE pages")
	}

	ide := t.TempDir()
	for _, slug := range ideOrder {
		if err := os.WriteFile(filepath.Join(ide, slug+".md"), []byte("# "+slug+"\n\nText.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out = t.TempDir()
	if err := run(out, self, ide, defaultURL, defaultRepo); err != nil {
		t.Fatal(err)
	}
	home, err = os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(home, []byte(`href="/ide/install.html"`)) {
		t.Error("the home page does not link the IDE pages")
	}
	page, err := os.ReadFile(filepath.Join(out, "app", "getting-started.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(page, []byte(`ide/install.html`)) {
		t.Error("an app page's sidebar does not link the IDE pages")
	}
}
