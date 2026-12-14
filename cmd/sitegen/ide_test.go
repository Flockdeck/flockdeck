package main

import (
	"fmt"
	"html"
	"strings"
	"testing"
)

// candidateVersion is the release candidate the tests of the install
// section's label and links generate the site for.
const candidateVersion = "v9.9.9-rc.1"

// releaseSums is a checksums.txt for version that gives every file the
// install section offers, and the ones it does not, a SHA-256 of its own.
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

// installSection is the landing page's install section, which offers the
// release's files.
func installSection(t *testing.T, page string) string {
	t.Helper()
	start := strings.Index(page, `<section class="band" id="install">`)
	if start < 0 {
		t.Fatal("the page has no install section")
	}
	end := strings.Index(page[start:], "</section>")
	return page[start : start+end]
}

// offered is the files the install section's buttons link, by address.
func offered(section string) map[string]bool {
	seen := map[string]bool{}
	for _, m := range downloadLink.FindAllStringSubmatch(section, -1) {
		if href := urlAttr.FindStringSubmatch(m[0]); href != nil {
			seen[html.UnescapeString(href[1])] = true
		}
	}
	return seen
}

// The install section offers every Windows, macOS and Linux file ideSystems
// lists, once: a release's under dl.flockdeck.ai's /latest/, by the names the
// publishing script gives them there, and a pre-release's, which moves
// nothing under /latest/, under its own version by their full names.
func TestInstallSectionLinksEveryFile(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rel  release
		base func(suffix string) string
	}{
		{testRelease(), func(suffix string) string { return downloadsURL + "/latest/flockdeck_" + suffix }},
		{candidate(t), func(suffix string) string {
			return downloadsURL + "/" + candidateVersion + "/flockdeck_" + candidateVersion + "_" + suffix
		}},
	} {
		_, pages := generateFor(t, c.rel)
		seen := offered(installSection(t, pages["index.html"]))
		want := 0
		for _, s := range ideSystems {
			for _, f := range s.Files {
				want++
				if url := c.base(f.Suffix); !seen[url] {
					t.Errorf("%s: the install section does not link %s", c.rel.Version, url)
				}
			}
		}
		if len(seen) != want {
			t.Errorf("%s: the install section links %d files, want %d", c.rel.Version, len(seen), want)
		}
	}
}

// The section says what a visitor needs before opening a download: that it
// is a release candidate, how to get past SmartScreen and Gatekeeper, where
// the signed checksums are and each file's SHA-256 under the name it is
// linked by, the docs to read first, and where older releases are. Links to
// the section's old #ide address still arrive in it.
func TestInstallSectionSaysWhatToKnow(t *testing.T) {
	t.Parallel()
	_, pages := generateFor(t, candidate(t))
	section := installSection(t, pages["index.html"])
	for _, want := range []string{
		`id="ide"`,
		`href="` + defaultRepo + `/releases/download/` + candidateVersion + `/checksums.txt"`,
		`href="` + defaultRepo + `/releases/download/` + candidateVersion + `/checksums.txt.sig"`,
		`href="https://docs.flockdeck.ai/ide/first-run.html"`,
		`href="https://docs.flockdeck.ai/ide/headless.html"`,
		`href="` + defaultRepo + `/releases"`,
		fmt.Sprintf("%064x  flockdeck_%s_windows-installer.exe", 1, candidateVersion),
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the install section does not have %s", want)
		}
	}
	text := html.UnescapeString(anyTag.ReplaceAllString(section, ""))
	text = strings.Join(strings.Fields(text), " ")
	for _, want := range []string{
		"Release candidate",
		candidateVersion,
		"SmartScreen",
		"More info, then Run anyway",
		"Privacy & Security, click Open Anyway",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the install section does not say %q", want)
		}
	}

	_, pages = generate(t)
	release := installSection(t, pages["index.html"])
	if want := fmt.Sprintf("%064x  flockdeck_windows-installer.exe", 1); !strings.Contains(release, want) {
		t.Errorf("a release's SHA-256 list does not name the files as they are linked: no %q", want)
	}
}

// The label follows the tag: a release candidate says so, another
// pre-release says that, and a release says neither.
func TestReleaseLabel(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	_, pages := generate(t)
	page := pages["licences.html"]
	from, to := strings.Index(page, `id="desktop"`), strings.Index(page, `id="relay"`)
	if from < 0 || to < from {
		t.Fatal("licences.html has no IDE section before the relay's")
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
