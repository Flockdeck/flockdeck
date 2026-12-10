package main

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"testing"
)

// candidateVersion is the release candidate the tests of the #ide section's
// label generate the site for.
const candidateVersion = "v9.9.9-rc.1"

// releaseSums is a checksums.txt for version that gives every file the #ide
// section offers, and the ones it does not, a SHA-256 of its own.
func releaseSums(version string) string {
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

// candidate is a release candidate to generate the site for.
func candidate(t *testing.T) release {
	t.Helper()
	rel, err := parseRelease(candidateVersion, []byte(releaseSums(candidateVersion)), defaultRepo)
	if err != nil {
		t.Fatal(err)
	}
	return rel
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
	version := testRelease().Version
	base := defaultRepo + "/releases/download/" + version + "/"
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
			if name := "flockdeck_" + version + "_" + f.Suffix; !seen[name] {
				t.Errorf("the #ide section has no download for %s", name)
			}
		}
	}
	if len(seen) != want {
		t.Errorf("the #ide section links %d files, want %d", len(seen), want)
	}
	for _, suffix := range []string{"windows-installer.exe", "windows_amd64.zip", "darwin_arm64.zip", "darwin_amd64.zip", "linux_amd64.deb", "linux_arm64.rpm", "linux_amd64.tar.gz"} {
		if !seen["flockdeck_"+version+"_"+suffix] {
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
	_, pages := generateFor(t, candidate(t))
	page := pages["index.html"]
	section := ideSection(t, page)
	for _, want := range []string{
		`href="` + defaultRepo + `/releases/download/` + candidateVersion + `/checksums.txt"`,
		`href="` + defaultRepo + `/releases/download/` + candidateVersion + `/checksums.txt.sig"`,
		`href="https://docs.flockdeck.ai/ide/first-run.html"`,
		`href="https://docs.flockdeck.ai/ide/headless.html"`,
		`href="` + defaultRepo + `/releases"`,
		fmt.Sprintf("%064x  flockdeck_%s_windows-installer.exe", 1, candidateVersion),
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the #ide section does not have %s", want)
		}
	}
	text := html.UnescapeString(anyTag.ReplaceAllString(section, ""))
	text = strings.Join(strings.Fields(text), " ")
	for _, want := range []string{
		"Release candidate",
		candidateVersion,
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

// The label follows the tag: a release candidate says so, another
// pre-release says that, and a release says neither.
func TestReleaseLabel(t *testing.T) {
	for _, c := range []struct {
		version        string
		candidate, pre bool
	}{
		{"v1.0.0-rc.1", true, true},
		{"v1.1.0-beta.2", false, true},
		{"v1.0.0", false, false},
	} {
		r := release{Version: c.version}
		if r.Candidate() != c.candidate || r.Prerelease() != c.pre {
			t.Errorf("%s: Candidate %v, Prerelease %v; want %v, %v", c.version, r.Candidate(), r.Prerelease(), c.candidate, c.pre)
		}
	}
}

// The licences page lists the IDE's components in a section of their own,
// and they lead to the licence at the top of the page.
func TestLicencesCoverTheIDE(t *testing.T) {
	_, pages := generate(t)
	page := pages["licences.html"]
	from, to := strings.Index(page, `id="desktop"`), strings.Index(page, `id="phone"`)
	if from < 0 || to < from {
		t.Fatal("licences.html has no IDE section before the phone client's")
	}
	ide := page[from:to]
	for _, want := range []string{"coder/websocket", "CodeMirror"} {
		if !strings.Contains(ide, want) {
			t.Errorf("the IDE's section does not name %s", want)
		}
	}
	if !strings.Contains(ide, `href="#flockdeck"`) {
		t.Error("the IDE's notices do not lead to the licence")
	}
	if strings.Contains(page, "v0.9") {
		t.Error("the licences page still describes the earlier desktop app")
	}
}
