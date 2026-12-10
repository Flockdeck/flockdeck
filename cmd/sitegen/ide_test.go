package main

import (
	"crypto/ed25519"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// testIDEVersion is the IDE release the tests generate the site for.
const testIDEVersion = "v9.9.9-rc.1"

// ideSums is a checksums.txt for version that gives every file the #ide
// section offers, and the ones it does not, a SHA-256 of its own.
func ideSums(version string) string {
	var b strings.Builder
	i := 0
	for _, s := range ideSystems {
		for _, f := range s.Files {
			fmt.Fprintf(&b, "%064x  flockdeck_%s_%s\n", i+1, version, f.Suffix)
			i++
		}
	}
	for _, extra := range []string{"darwin_amd64.tar.gz", "darwin_arm64.tar.gz", "web.tar.gz", "web_hashes.txt"} {
		fmt.Fprintf(&b, "%064x  flockdeck_%s_%s\n", 0xff00+i, version, extra)
		i++
	}
	return b.String()
}

// testIDE is the IDE release the tests generate the site for.
func testIDE(t *testing.T) *ideRelease {
	t.Helper()
	ide, err := parseIDERelease(testIDEVersion, []byte(ideSums(testIDEVersion)), defaultRepo)
	if err != nil {
		t.Fatal(err)
	}
	return ide
}

// ideSection is the landing page's #ide section.
func ideSection(t *testing.T, page string) string {
	t.Helper()
	start := strings.Index(page, `<section class="band" id="ide">`)
	if start < 0 {
		t.Fatal("the page has no #ide section")
	}
	end := strings.Index(page[start:], "</section>")
	return page[start : start+end]
}

var ideLink = regexp.MustCompile(`(?s)<a\s[^>]*\bclass="[^"]*\bide-download\b[^"]*"[^>]*\bhref="([^"]+)"[^>]*>(.*?)</a>`)

// The #ide section offers every Windows, macOS and Linux file it lists, each
// by its full versioned name on the GitHub release, and nothing under
// dl.flockdeck.ai's /latest/.
func TestIDESectionLinksEveryFileOnItsRelease(t *testing.T) {
	_, page := home(t)
	section := ideSection(t, page)
	base := defaultRepo + "/releases/download/" + testIDEVersion + "/"
	seen := map[string]bool{}
	for _, m := range ideLink.FindAllStringSubmatch(section, -1) {
		name, ok := strings.CutPrefix(html.UnescapeString(m[1]), base)
		if !ok {
			t.Errorf("IDE download %s is not under %s", m[1], base)
			continue
		}
		seen[name] = true
	}
	want := 0
	for _, s := range ideSystems {
		for _, f := range s.Files {
			want++
			if name := "flockdeck_" + testIDEVersion + "_" + f.Suffix; !seen[name] {
				t.Errorf("the #ide section has no download for %s", name)
			}
		}
	}
	if len(seen) != want {
		t.Errorf("the #ide section links %d files, want %d", len(seen), want)
	}
	for _, suffix := range []string{"windows-installer.exe", "windows_amd64.zip", "darwin_arm64.zip", "darwin_amd64.zip", "linux_amd64.deb", "linux_arm64.rpm", "linux_amd64.tar.gz"} {
		if !seen["flockdeck_"+testIDEVersion+"_"+suffix] {
			t.Errorf("the #ide section does not offer %s", suffix)
		}
	}
	if strings.Contains(section, "/latest/") {
		t.Error("the #ide section links something under /latest/")
	}
}

// The section says what a visitor needs before opening a download: that it
// is a release candidate, how to get past SmartScreen and Gatekeeper, where
// the signed checksums are and each file's SHA-256, the docs to read first,
// and where older releases are.
func TestIDESectionSaysWhatToKnow(t *testing.T) {
	_, page := home(t)
	section := ideSection(t, page)
	for _, want := range []string{
		`href="` + defaultRepo + `/releases/download/` + testIDEVersion + `/checksums.txt"`,
		`href="` + defaultRepo + `/releases/download/` + testIDEVersion + `/checksums.txt.sig"`,
		`href="https://docs.flockdeck.ai/ide/first-run.html"`,
		`href="https://docs.flockdeck.ai/ide/headless.html"`,
		`href="https://docs.flockdeck.ai/ide/updating.html"`,
		`href="` + defaultRepo + `/releases"`,
		fmt.Sprintf("%064x  flockdeck_%s_windows-installer.exe", 1, testIDEVersion),
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the #ide section does not have %s", want)
		}
	}
	text := html.UnescapeString(anyTag.ReplaceAllString(section, ""))
	text = strings.Join(strings.Fields(text), " ")
	for _, want := range []string{
		"Release candidate",
		testIDEVersion,
		"SmartScreen",
		"More info, then Run anyway",
		"Gatekeeper",
		"Control-click it in Finder, choose Open",
		"Open Anyway",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the #ide section does not say %q", want)
		}
	}
	if !strings.Contains(page, `<a href="#ide">`) {
		t.Error("the install section does not point to the IDE downloads")
	}
}

// Without an IDE release the page is as it was: no #ide section and no link
// to one.
func TestNoIDEReleaseMeansNoIDESection(t *testing.T) {
	dir := t.TempDir()
	if err := run(dir, defaultRepo, defaultModule, defaultURL, testRelease(), nil); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`id="ide"`, `href="#ide"`, "ide-download"} {
		if strings.Contains(string(b), s) {
			t.Errorf("with no IDE release the page still has %s", s)
		}
	}
}

// The label follows the tag: a release candidate says so, another
// pre-release says that, and a release says neither.
func TestIDEReleaseLabel(t *testing.T) {
	for _, c := range []struct {
		version        string
		candidate, pre bool
	}{
		{"v1.0.0-rc.1", true, true},
		{"v1.1.0-beta.2", false, true},
		{"v1.0.0", false, false},
	} {
		r := &ideRelease{Version: c.version}
		if r.Candidate() != c.candidate || r.Prerelease() != c.pre {
			t.Errorf("%s: Candidate %v, Prerelease %v; want %v, %v", c.version, r.Candidate(), r.Prerelease(), c.candidate, c.pre)
		}
	}
}

// sitegen takes an IDE release's checksums only with a trusted release key's
// signature beside them, wants the tag and the checksums together, and
// refuses checksums that miss a file the section offers or a tag that is not
// an IDE release's.
func TestSitegenChecksTheIDEChecksums(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signed := []byte(ideSums("v1.2.3-rc.1"))
	for _, c := range []struct {
		name      string
		sums, sig []byte
		ok        bool
	}{
		{"signed by the release key", signed, selfupdate.Sign(key, signed), true},
		{"with no signature beside it", signed, nil, false},
		{"signed by another key", signed, selfupdate.Sign(other, signed), false},
		{"changed after it was signed", []byte(strings.Replace(string(signed), "0", "1", 1)), selfupdate.Sign(key, signed), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "checksums.txt")
			if err := os.WriteFile(path, c.sums, 0o644); err != nil {
				t.Fatal(err)
			}
			if c.sig != nil {
				if err := os.WriteFile(path+".sig", c.sig, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ide, err := readIDERelease("v1.2.3-rc.1", path, defaultRepo, []ed25519.PublicKey{pub})
			if c.ok && (err != nil || ide == nil) {
				t.Errorf("readIDERelease gave %v, %v; want the release", ide, err)
			}
			if !c.ok && err == nil {
				t.Error("the checksums were taken")
			}
		})
	}

	if ide, err := readIDERelease("", "", defaultRepo, nil); ide != nil || err != nil {
		t.Errorf("with neither flag readIDERelease gave %v, %v; want nothing", ide, err)
	}
	for _, c := range []struct{ version, path string }{{"v1.2.3", ""}, {"", "checksums.txt"}} {
		if _, err := readIDERelease(c.version, c.path, defaultRepo, nil); err == nil || !strings.Contains(err.Error(), "go together") {
			t.Errorf("readIDERelease(%q, %q) = %v; want both asked for", c.version, c.path, err)
		}
	}
	for _, tag := range []string{"v0.9.4", "ide-v0.1.3"} {
		if _, err := parseIDERelease(tag, []byte(ideSums(tag)), defaultRepo); err == nil {
			t.Errorf("%s was taken as an IDE release", tag)
		}
	}
	short := strings.Join(strings.Split(ideSums("v1.2.3"), "\n")[1:], "\n")
	if _, err := parseIDERelease("v1.2.3", []byte(short), defaultRepo); err == nil || !strings.Contains(err.Error(), "windows-installer.exe") {
		t.Errorf("checksums missing the installer gave %v", err)
	}
}

// The site offers the IDE and links the old desktop app, so the licences page
// lists the components of each, in a section of its own, and each leads to
// the licence at the top of the page.
func TestLicencesCoverTheIDEAndTheOldApp(t *testing.T) {
	_, pages := generate(t)
	page := pages["licences.html"]
	section := func(id, next string) string {
		from, to := strings.Index(page, `id="`+id+`"`), strings.Index(page, `id="`+next+`"`)
		if from < 0 || to < from {
			t.Fatalf("licences.html has no section %s before %s", id, next)
		}
		return page[from:to]
	}
	ide, classic := section("desktop", "classic"), section("classic", "phone")
	for _, want := range []string{"coder/websocket", "CodeMirror"} {
		if !strings.Contains(ide, want) {
			t.Errorf("the IDE's section does not name %s", want)
		}
	}
	for _, want := range []string{"github.com/xtaci/smux", "github.com/aymanbagabas/go-pty", "xterm.js", "htm"} {
		if !strings.Contains(classic, want) {
			t.Errorf("the desktop app v0.9 section does not name %s", want)
		}
	}
	for name, s := range map[string]string{"IDE": ide, "v0.9": classic} {
		if !strings.Contains(s, `href="#flockdeck"`) {
			t.Errorf("the %s notices do not lead to the licence", name)
		}
	}
	if !strings.Contains(page, `href="#classic"`) {
		t.Error("the licences page's contents do not list the desktop app v0.9")
	}
}
