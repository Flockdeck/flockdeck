package main

import (
	"bytes"
	"html"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/brand"
	"github.com/jmwri/flockdeck/internal/siteout"
)

// Nobody should have to clear a cache to see the site as it now is. So every
// stylesheet, font and image a page fetches is served under a name that
// carries its content's fingerprint, which nginx serves as immutable: a
// changed file is a new name, and a page that is revalidated on every visit
// asks for it. The fingerprint has to be the content's, or a changed file
// could keep an old name.
func TestEveryLinkedFileCarriesItsFingerprint(t *testing.T) {
	t.Parallel()
	dir, pages := generate(t)
	css, err := os.ReadFile(filepath.Join(dir, servedAs(t, dir, "site.css")))
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, page := range pages {
		for _, tag := range fetchTag.FindAllString(page, -1) {
			for _, m := range fetchAttr.FindAllStringSubmatch(tag, -1) {
				for _, cand := range strings.Split(m[1], ",") {
					if f := strings.Fields(cand); len(f) > 0 {
						refs = append(refs, html.UnescapeString(f[0]))
					}
				}
			}
		}
	}
	for _, m := range cssURL.FindAllStringSubmatch(string(css), -1) {
		refs = append(refs, m[1])
	}
	// Asked for by name, whatever a page says: see servedByName. A feed reader
	// keeps the feed's address and asks for it again, so it keeps its name.
	byName := map[string]bool{"favicon.ico": true, "favicon.svg": true, "apple-touch-icon.png": true, "releases.atom": true}
	checked := 0
	for _, ref := range refs {
		if elsewhere.MatchString(ref) || byName[ref] {
			continue
		}
		if !siteout.HashedName.MatchString(ref) {
			t.Errorf("%s is linked by a name with no fingerprint, so a browser that has it keeps showing it after it changes", ref)
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(ref)))
		if err != nil {
			continue // TestPageReferencesResolve says so
		}
		ext := filepath.Ext(ref)
		base := strings.TrimSuffix(ref, ext)
		if got := siteout.Fingerprint(base[:len(base)-11]+ext, body); got != ref {
			t.Errorf("%s holds what would be named %s", ref, got)
		}
		checked++
	}
	if checked < 10 {
		t.Errorf("only %d fingerprinted files are linked; the stylesheet and both fonts should be", checked)
	}
}

// The site is generated into its own repository, over what was there. A file
// a run before wrote and this one did not, a fingerprinted name whose content
// has changed or the plain name an asset had before it was fingerprinted,
// would go on being served, so it is taken out. What the repository has of
// its own is left alone.
func TestARegenerationLeavesNothingStale(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stale := []string{"site.css", "fonts/jetbrains-mono.woff2", "site.0123456789.css", "fonts/ibm-plex-sans.abcdef0123.woff2", "fonts/ibm-plex-sans.woff2"}
	kept := []string{"Dockerfile", "nginx.conf", "README.md", "notes.1234.txt"}
	for _, name := range append(append([]string{}, stale...), kept...) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("from before"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(dir, defaultRepo, defaultModule, defaultURL, testRelease()); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, name := range stale {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err == nil {
			t.Errorf("%s was left in the site", name)
		}
	}
	for _, name := range kept {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s, which the site's repository has of its own, was taken out", name)
		}
	}
	servedAs(t, dir, "site.css")
	servedAs(t, dir, "fonts/ibm-plex-sans.woff2")
}

// A page that was open before a deploy goes on asking for the files it names
// after it, a lazy screenshot or another srcset candidate, and during a
// rolling deploy an old page can ask a server already on the new image. So a
// regeneration keeps the fingerprinted files the pages it replaces linked,
// directly or through their stylesheet, and the next regeneration, whose
// pages being replaced no longer link them, takes them out. A fingerprinted
// file that no page before linked goes at once.
func TestARegenerationKeepsWhatThePagesBeforeItLinked(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The generation before: pages naming files whose content has changed
	// since, one of them only through the stylesheet.
	previous := []string{"site.aaaaaaaaaa.css", "fonts/ibm-plex-sans.bbbbbbbbbb.woff2", "deck.cccccccccc.png", "deck-1584.dddddddddd.png", "og.eeeeeeeeee.png"}
	write("index.html", `<link rel="stylesheet" href="site.aaaaaaaaaa.css">`+
		`<meta property="og:image" content="`+defaultURL+`/og.eeeeeeeeee.png">`+
		`<img src="deck.cccccccccc.png" srcset="deck-1584.dddddddddd.png 1584w, deck.cccccccccc.png 3168w">`)
	write("site.aaaaaaaaaa.css", `@font-face { src: url("fonts/ibm-plex-sans.bbbbbbbbbb.woff2") }`)
	for _, name := range previous[1:] {
		write(name, "from before")
	}
	older := []string{"site.ffffffffff.css", "fonts/ibm-plex-sans.9999999999.woff2", "shot.8888888888.png"}
	for _, name := range older {
		write(name, "from long before")
	}

	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
		return err == nil
	}
	if err := run(dir, defaultRepo, defaultModule, defaultURL, testRelease()); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, name := range previous {
		if !exists(name) {
			t.Errorf("%s, which the pages before this regeneration linked, was taken out", name)
		}
	}
	for _, name := range older {
		if exists(name) {
			t.Errorf("%s, which no page before this regeneration linked, was left in the site", name)
		}
	}

	if err := run(dir, defaultRepo, defaultModule, defaultURL, testRelease()); err != nil {
		t.Fatalf("second run: %v", err)
	}
	for _, name := range previous {
		if exists(name) {
			t.Errorf("%s was left in the site a second regeneration after the pages that linked it", name)
		}
	}
	// The site's own files are there, each once.
	servedAs(t, dir, "site.css")
	servedAs(t, dir, "fonts/ibm-plex-sans.woff2")
}

// The site is deployed from its repository's commits, so the generation being
// served is the committed one. Two regenerations before a commit took each
// other's pages as the generation before, and the second took out the files
// the committed pages, the ones being served, still link. A regeneration keeps
// those until a commit no longer links them.
func TestARegenerationKeepsWhatTheCommittedPagesLink(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git to commit the site with")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=sitegen test",
			"-c", "user.email=sitegen@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
		return err == nil
	}
	// The generation being served: committed, with a page naming files one
	// of them only through the stylesheet.
	served := []string{"site.aaaaaaaaaa.css", "fonts/ibm-plex-sans.bbbbbbbbbb.woff2", "deck.cccccccccc.png"}
	git("init", "-q")
	write("index.html", `<link rel="stylesheet" href="site.aaaaaaaaaa.css"><img src="deck.cccccccccc.png">`)
	write("site.aaaaaaaaaa.css", `@font-face { src: url("fonts/ibm-plex-sans.bbbbbbbbbb.woff2") }`)
	for _, name := range served[1:] {
		write(name, "from the commit")
	}
	git("add", "-A")
	git("commit", "-q", "-m", "the generation being served")

	for i := 1; i <= 2; i++ {
		if err := run(dir, defaultRepo, defaultModule, defaultURL, testRelease()); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		for _, name := range served {
			if !exists(name) {
				t.Errorf("%s, which the committed pages link, was taken out by regeneration %d before a commit", name, i)
			}
		}
	}

	// Once the new generation is committed, nothing being served links the
	// old one, and the next regeneration takes it out.
	git("add", "-A")
	git("commit", "-q", "-m", "the next generation")
	if err := run(dir, defaultRepo, defaultModule, defaultURL, testRelease()); err != nil {
		t.Fatalf("run after the commit: %v", err)
	}
	for _, name := range served {
		if exists(name) {
			t.Errorf("%s was left in the site after a commit whose pages no longer link it", name)
		}
	}
	servedAs(t, dir, "site.css")
}

// Slack, Discord and X keep the picture address a shared link gave them, and
// fetch the picture from it again when their copy expires. The pages named a
// fingerprinted copy, which a regeneration takes out two after the picture
// changes, so links shared before then went blank. Every page names the
// social card at https://flockdeck.ai/og.png, which stays, and a
// regeneration over a site that has it writes the card there.
func TestTheSocialCardKeepsItsOldAddress(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "og.png"), []byte("from before"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := run(dir, defaultRepo, defaultModule, defaultURL, testRelease()); err != nil {
			t.Fatalf("run: %v", err)
		}
	}
	want, err := assets.ReadFile("assets/shots/og.png")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "og.png"))
	if err != nil {
		t.Fatalf("the site has no og.png: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("og.png is %d bytes, not the %d of the social card", len(got), len(want))
	}
	og := defaultURL + "/og.png"
	for _, name := range []string{"index.html", "privacy.html", "terms.html", "licences.html"} {
		page, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, meta := range []string{`<meta property="og:image" content="` + og + `">`, `<meta name="twitter:image" content="` + og + `">`} {
			if !strings.Contains(string(page), meta) {
				t.Errorf("%s does not give %s as its image for a shared link: want %s", name, og, meta)
			}
		}
	}
}

// The site is the same bytes whichever checkout generates it: a Windows
// working tree holds the assets with CRLF, and writing them out that way would
// rewrite every line of the site's repository the next time a Linux machine
// regenerated it.
func TestTextFilesUseLF(t *testing.T) {
	t.Parallel()
	dir, _ := generate(t)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, ".png") || strings.HasSuffix(path, ".gif") || strings.HasSuffix(path, ".ico") || strings.HasSuffix(path, ".woff2") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "\r\n") {
			t.Errorf("%s is written with CRLF line endings", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Every page names all three icons, and each is written beside it: the SVG
// for browsers that show one, favicon.ico for those that do not and for
// whatever asks for /favicon.ico unprompted, and the home-screen icon.
//
// What is checked is what was written, not what was embedded. The site's
// text files are all written with LF, and an image passed through that loses
// every CR in it: a PNG's signature holds one, and favicon.ico held four. Both
// were written broken before this looked at the files themselves.
func TestEveryPageHasItsIcons(t *testing.T) {
	t.Parallel()
	dir, pages := generate(t)
	written := map[string][]byte{}
	for _, name := range []string{"favicon.svg", "favicon.ico", "apple-touch-icon.png"} {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("the site has no %s: %v", name, err)
			continue
		}
		written[name] = body
	}
	for _, name := range []string{"favicon.ico", "apple-touch-icon.png"} {
		want, err := brand.File(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(written[name], want) {
			t.Errorf("%s was written as %d bytes, not the %d it is", name, len(written[name]), len(want))
		}
	}
	if len(pages) == 0 {
		t.Fatal("the site has no pages")
	}
	for page, body := range pages {
		for _, link := range []string{
			`<link rel="icon" href="favicon.ico" sizes="16x16 20x20 24x24 32x32 40x40 48x48 64x64 96x96 128x128 256x256">`,
			`<link rel="icon" href="favicon.svg" type="image/svg+xml">`,
			`<link rel="apple-touch-icon" href="apple-touch-icon.png">`,
		} {
			if !strings.Contains(body, link) {
				t.Errorf("%s does not name its icon: %s", page, link)
			}
		}
	}
	if _, err := png.Decode(bytes.NewReader(written["apple-touch-icon.png"])); err != nil {
		t.Errorf("apple-touch-icon.png as written: %v", err)
	}
}
