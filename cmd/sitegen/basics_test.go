package main

import (
	"html"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A link to any page, shared somewhere, shows its title, what it says of
// itself and the social card, at the card's own size, from the site's own
// address.
func TestEveryPageCanBeShared(t *testing.T) {
	t.Parallel()
	dir, got := generate(t)
	f, err := os.Open(filepath.Join(dir, "og.png"))
	if err != nil {
		t.Fatal(err)
	}
	card, err := png.DecodeConfig(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		name := p.Path
		if name == "" {
			name = "index.html"
		}
		data := page{Social: p.Social, Description: p.Description}
		for _, want := range []string{
			`<meta property="og:title" content="` + html.EscapeString(p.Title) + `">`,
			`<meta property="og:description" content="` + html.EscapeString(data.Summary()) + `">`,
			`<meta property="og:url" content="` + defaultURL + "/" + p.Path + `">`,
			`<meta property="og:image" content="` + defaultURL + `/og.png">`,
			`<meta property="og:image:width" content="` + strconv.Itoa(card.Width) + `">`,
			`<meta property="og:image:height" content="` + strconv.Itoa(card.Height) + `">`,
			`<meta property="og:image:alt" content="`,
			`<meta name="twitter:card" content="summary_large_image">`,
		} {
			if !strings.Contains(got[name], want) {
				t.Errorf("%s has no %s", name, want)
			}
		}
	}
}

// The text does not move when the site's fonts arrive: every page asks for
// the body font before the stylesheet does, each font is shown in a stand-in
// face until it has arrived rather than leaving the text invisible, and that
// stand-in is a face sized to match it.
func TestFontsDoNotMoveTheText(t *testing.T) {
	t.Parallel()
	dir, got := generate(t)
	for name, page := range got {
		if !regexp.MustCompile(`<link rel="preload" href="fonts/ibm-plex-sans\.[0-9a-f]{10}\.woff2" as="font" type="font/woff2" crossorigin>`).MatchString(page) {
			t.Errorf("%s does not preload the body font", name)
		}
	}
	css, err := os.ReadFile(filepath.Join(dir, servedAs(t, dir, "site.css")))
	if err != nil {
		t.Fatal(err)
	}
	faces := regexp.MustCompile(`(?s)@font-face\s*\{[^}]*\}`).FindAllString(string(css), -1)
	web := 0
	for _, face := range faces {
		family := regexp.MustCompile(`font-family:\s*"([^"]+)"`).FindStringSubmatch(face)
		if family == nil {
			t.Errorf("a face has no family: %s", face)
			continue
		}
		if strings.Contains(face, "url(") {
			web++
			if !strings.Contains(face, "font-display: swap") {
				t.Errorf("%s hides the text until it arrives: no font-display: swap", family[1])
			}
			if !strings.Contains(string(css), `"`+family[1]+`", "`+family[1]+` Fallback"`) {
				t.Errorf("no font stack names %s's stand-in right after it", family[1])
			}
			continue
		}
		for _, d := range []string{"src: local(", "size-adjust:", "ascent-override:", "descent-override:", "line-gap-override:"} {
			if !strings.Contains(face, d) {
				t.Errorf("the stand-in %s has no %s", family[1], d)
			}
		}
	}
	if web != 2 {
		t.Errorf("site.css has %d web fonts, want IBM Plex Sans and JetBrains Mono", web)
	}
}

// The home page says what is new in the newest release, in its notes' first
// paragraph, and links the rest of its notes. With no notes it says nothing.
func TestTheHomePageSaysWhatsNew(t *testing.T) {
	t.Parallel()
	_, page := home(t)
	at := strings.Index(page, `<section class="band news" id="whats-new">`)
	if at < 0 {
		t.Fatal("the home page has no What's new section")
	}
	section := page[at : at+strings.Index(page[at:], "</section>")]
	for _, want := range []string{"<h2>What's new in v9.9.9</h2>", "<p>Search the docs.</p>", `<a href="releases.html#v9-9-9">Read the v9.9.9 notes</a>`} {
		if !strings.Contains(section, want) {
			t.Errorf("the What's new section has no %s:\n%s", want, section)
		}
	}

	rel := testRelease()
	rel.Notes = nil
	_, pages := generateFor(t, rel)
	if strings.Contains(pages["index.html"], `id="whats-new"`) {
		t.Error("with no notes, the home page still has a What's new section")
	}
}
