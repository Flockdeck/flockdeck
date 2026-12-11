package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A page is cut into parts at its second- and third-level headings. Each part
// has its heading's words and the anchor the rendered page gives that
// heading, and its text has every word under it, code and table cells
// included, with no markup. A deeper heading stays in the part above it.
func TestPagePartsFollowTheHeadings(t *testing.T) {
	dir := t.TempDir()
	src := "# Pairing\n\nPair a **phone** with [the link](x.md) from <https://flockdeck.ai>.\n\n" +
		"## Scan the `QR` code\n\nOpen Settings.\n\n```sh\nflockdeck remote pair\n```\n\n" +
		"| Key | Does |\n| --- | --- |\n| Ctrl+K | Commit |\n\n" +
		"### By email\n\nAsk for a link.\n\n#### Small print\n\nIt expires.\n\n<div>raw</div>\n"
	if err := os.WriteFile(filepath.Join(dir, "pairing.md"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	pages, err := loadSection(dir, "testOrder", []string{"pairing"})
	if err != nil {
		t.Fatal(err)
	}
	got := pages[0].parts
	want := []part{
		{heading: "", anchor: "", text: "Pair a phone with the link from https://flockdeck.ai."},
		{heading: "Scan the QR code", anchor: "scan-the-qr-code", text: "Open Settings. flockdeck remote pair Key Does Ctrl+K Commit"},
		{heading: "By email", anchor: "by-email", text: "Ask for a link. Small print It expires."},
	}
	if len(got) != len(want) {
		t.Fatalf("parts = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("part %d = %+v, want %+v", i, got[i], want[i])
		}
		if want[i].anchor != "" && !strings.Contains(pages[0].html, `id="`+want[i].anchor+`"`) {
			t.Errorf("the page has no heading with the id %q its index entry links", want[i].anchor)
		}
	}
}

// The index lists every part of every page, in the sidebar's order, each
// with its page's title, section and address, and its heading's anchor.
func TestSearchIndexListsEveryPart(t *testing.T) {
	sections := []indexedSection{
		{"ide", ideTitle, []docPage{{slug: "install", title: "Install", parts: []part{{text: "Run the script."}, {heading: "Windows", anchor: "windows", text: "Use PowerShell."}}}}},
		{"self-hosting", selfHostTitle, []docPage{{slug: "overview", title: "Overview", parts: []part{{text: "The relay <sealed> & safe."}}}}},
	}
	body, err := searchIndex(sections)
	if err != nil {
		t.Fatal(err)
	}
	var got []searchEntry
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	want := []searchEntry{
		{Title: "Install", Section: ideTitle, URL: "/ide/install.html", Text: "Run the script."},
		{Title: "Install", Section: ideTitle, Heading: "Windows", URL: "/ide/install.html#windows", Text: "Use PowerShell."},
		{Title: "Overview", Section: selfHostTitle, URL: "/self-hosting/overview.html", Text: "The relay <sealed> & safe."},
	}
	if len(got) != len(want) {
		t.Fatalf("index = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if !strings.Contains(string(body), "<sealed> &") {
		t.Error("the index escapes text that search.js only ever reads as text")
	}
	again, _ := searchIndex(sections)
	if string(again) != string(body) {
		t.Error("the same pages made a different index")
	}
}

// Every page loads the search script from the docs' own host and names the
// index, both under fingerprinted names, and both files are written. The box
// starts hidden, and nothing on the page runs inline.
func TestRunWritesTheSearch(t *testing.T) {
	section := func(order []string) string {
		dir := t.TempDir()
		for _, slug := range order {
			body := "# " + strings.ToUpper(slug[:1]) + slug[1:] + "\n\nAbout " + slug + ".\n\n## Details\n\nMore.\n"
			if err := os.WriteFile(filepath.Join(dir, slug+".md"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	out := t.TempDir()
	if err := run(out, section(selfHostOrder), section(ideOrder), defaultURL, defaultRepo); err != nil {
		t.Fatal(err)
	}
	script := regexp.MustCompile(`<script src="/(search\.[0-9a-f]{10}\.js)" defer></script>`)
	index := regexp.MustCompile(`<div class="search" role="search" data-index="/(search\.[0-9a-f]{10}\.json)" hidden>`)
	for _, page := range []string{"index.html", "ide/install.html", "self-hosting/overview.html"} {
		body, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(page)))
		if err != nil {
			t.Fatal(err)
		}
		js, idx := script.FindSubmatch(body), index.FindSubmatch(body)
		if js == nil || idx == nil {
			t.Fatalf("%s does not load the search script and name its index", page)
		}
		for _, f := range [][]byte{js[1], idx[1]} {
			if _, err := os.Stat(filepath.Join(out, string(f))); err != nil {
				t.Errorf("%s names %s: %v", page, f, err)
			}
		}
		if n := strings.Count(string(body), "<script"); n != 1 {
			t.Errorf("%s has %d scripts, want the search script alone", page, n)
		}
	}

	matches, _ := filepath.Glob(filepath.Join(out, "search.*.json"))
	if len(matches) != 1 {
		t.Fatalf("the site holds %d search indexes, want 1", len(matches))
	}
	body, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	var entries []searchEntry
	if err := json.Unmarshal(body, &entries); err != nil {
		t.Fatal(err)
	}
	if want := 2 * (len(ideOrder) + len(selfHostOrder)); len(entries) != want {
		t.Errorf("the index has %d entries, want %d: an introduction and a Details part for each page", len(entries), want)
	}
	if entries[1].URL != "/ide/install.html#details" || entries[1].Title != "Install" || entries[1].Section != ideTitle {
		t.Errorf("the install page's second part is %+v", entries[1])
	}
}
