package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/siteout"
)

// words is n words of filler text.
func words(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) }

// A page with enough words over enough sections lists its second-level
// headings, by their anchors, and nothing deeper. A page short of either
// lists nothing.
func TestALongPageListsItsSections(t *testing.T) {
	long := []part{
		{text: words(100)},
		{heading: "Install", anchor: "install", level: 2, text: words(300)},
		{heading: "On Windows", anchor: "on-windows", level: 3, text: words(100)},
		{heading: "Start", anchor: "start", level: 2, text: words(200)},
		{heading: "Stop", anchor: "stop", level: 2, text: words(100)},
	}
	got := pageContents(long)
	want := []heading{{"install", "Install"}, {"start", "Start"}, {"stop", "Stop"}}
	if len(got) != len(want) {
		t.Fatalf("contents = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("contents[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	if got := pageContents(long[:4]); got != nil {
		t.Errorf("a page of two sections lists %+v", got)
	}
	short := []part{
		{heading: "A", anchor: "a", level: 2, text: words(10)},
		{heading: "B", anchor: "b", level: 2, text: words(10)},
		{heading: "C", anchor: "c", level: 2, text: words(10)},
	}
	if got := pageContents(short); got != nil {
		t.Errorf("a short page lists %+v", got)
	}
}

// A page's opening is its title and lede, or its title alone where it has no
// lede, and the rest is everything after it.
func TestSplitOpening(t *testing.T) {
	for _, c := range []struct{ html, opening, rest string }{
		{"<h1>T</h1>\n<p class=\"doc-lede\">Lede.</p>\n<h2>A</h2>\n<p>Text.</p>\n", "<h1>T</h1>\n<p class=\"doc-lede\">Lede.</p>\n", "<h2>A</h2>\n<p>Text.</p>\n"},
		{"<h1>T</h1>\n<ul><li>x</li></ul>\n<p>Later.</p>\n", "<h1>T</h1>\n", "<ul><li>x</li></ul>\n<p>Later.</p>\n"},
		{"<p>No title.</p>\n", "", "<p>No title.</p>\n"},
	} {
		opening, rest := splitOpening(c.html)
		if opening != c.opening || rest != c.rest {
			t.Errorf("splitOpening(%q) = %q, %q; want %q, %q", c.html, opening, rest, c.opening, c.rest)
		}
	}
}

// Every code block is boxed with a hidden Copy button after it, its text
// untouched, and nothing else on the page is.
func TestEveryCodeBlockHasACopyButton(t *testing.T) {
	in := "<p>Run <code>x</code>:</p>\n<pre><code class=\"language-sh\">a $1\n&lt;b&gt;\n</code></pre>\n<pre><code>c\n</code></pre>\n"
	want := "<p>Run <code>x</code>:</p>\n" +
		"<div class=\"code\"><pre><code class=\"language-sh\">a $1\n&lt;b&gt;\n</code></pre><button type=\"button\" class=\"copy\" aria-live=\"polite\" hidden>Copy</button></div>\n" +
		"<div class=\"code\"><pre><code>c\n</code></pre><button type=\"button\" class=\"copy\" aria-live=\"polite\" hidden>Copy</button></div>\n"
	if got := withCopyButtons(in); got != want {
		t.Errorf("withCopyButtons:\n got %q\nwant %q", got, want)
	}
}

// A generated long page opens with its title and lede, then its contents,
// then its first section; a short page has no contents. Every page's code
// blocks have their Copy buttons, every page says the release it was last
// updated with and links that release's notes, and the one script carries
// both the search and the Copy buttons.
func TestRunShapesThePages(t *testing.T) {
	long := "# Long\n\nWhat this covers.\n\n## First\n\n" + words(400) + "\n\n```sh\nflockdeck start\n```\n\n## Second\n\n" + words(300) +
		"\n\n## Third\n\n" + words(200) + "\n"
	ide := writeSection(t, ideOrder, func(slug string) string {
		if slug == ideOrder[0] {
			return long
		}
		return "# " + slug + "\n\nText.\n"
	})
	out := t.TempDir()
	if err := run(out, plainSection(t, selfHostOrder), ide, defaultURL, defaultRepo, testVersion); err != nil {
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

	page := read("ide/" + ideOrder[0] + ".html")
	lede := strings.Index(page, `<p class="doc-lede">What this covers.</p>`)
	toc := strings.Index(page, `<nav class="page-toc" aria-label="On this page">`)
	first := strings.Index(page, `<h2 id="first">`)
	if lede < 0 || toc < lede || first < toc {
		t.Errorf("the long page is not title and lede, contents, then its first section (lede %d, contents %d, first %d)", lede, toc, first)
	}
	for _, link := range []string{`<a href="#first">First</a>`, `<a href="#second">Second</a>`, `<a href="#third">Third</a>`} {
		if !strings.Contains(page, link) {
			t.Errorf("the contents have no %s", link)
		}
	}
	if !strings.Contains(page, `<div class="code"><pre><code class="language-sh">flockdeck start`) || !strings.Contains(page, `class="copy" aria-live="polite" hidden>Copy</button></div>`) {
		t.Error("the long page's code block has no Copy button")
	}

	short := read("ide/" + ideOrder[1] + ".html")
	if strings.Contains(short, "page-toc") {
		t.Error("a short page has contents")
	}
	for _, p := range []string{page, short, read("self-hosting/overview.html")} {
		if !strings.Contains(p, `<p class="page-version">Last updated with <a href="https://flockdeck.ai/releases.html#v1-0-12">Flockdeck v1.0.12</a>.</p>`) {
			t.Error("a page does not say the release it was last updated with")
		}
	}

	script := read(regexp.MustCompile(`src="/(docs\.[0-9a-f]{10}\.js)"`).FindStringSubmatch(page)[1])
	for _, src := range scriptSources {
		b, err := assets.ReadFile("assets/" + src)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(script, string(siteout.LF(b))) {
			t.Errorf("docs.js does not carry %s", src)
		}
	}
}
