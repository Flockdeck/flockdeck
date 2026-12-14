package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/siteout"
)

// The licences page names every module the host program links, on every
// platform a release is built for. cmd/release holds THIRD-PARTY-NOTICES.md
// to the same; this holds the page to it, through the copy it is made from.
func TestLicencesNameEveryLinkedModule(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("asks the go command about every release platform")
	}
	_, pages := generate(t)
	licences := pages["licences.html"]
	root := filepath.Join("..", "..")
	goList := func(env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command("go", append([]string{"list"}, args...)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list %s: %v", strings.Join(args, " "), err)
		}
		return strings.TrimSpace(string(out))
	}
	self := goList(nil, "-m")
	for _, p := range licencePlatforms {
		out := goList([]string{"GOOS=" + p.OS, "GOARCH=" + p.Arch, "CGO_ENABLED=0"},
			"-deps", "-f", "{{with .Module}}{{.Path}}{{end}}", "./ide/cmd/flockdeck")
		for _, m := range strings.Fields(out) {
			if m != self && !strings.HasPrefix(m, self+"/") && !strings.Contains(licences, m) {
				t.Errorf("the host program links %s on %s/%s, which licences.html does not name", m, p.OS, p.Arch)
			}
		}
	}
}

// Every component on the licences page has its licence in full beside it,
// folded away under its name.
func TestEveryComponentHasItsLicenceText(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	page := pages["licences.html"]
	heads := regexp.MustCompile(`<h([2-4])[ >]`).FindAllStringSubmatchIndex(page, -1)
	components := 0
	for i, h := range heads {
		if page[h[2]:h[3]] != "4" {
			continue
		}
		components++
		end := len(page)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		if section := page[h[0]:end]; !strings.Contains(section, `<details class="licence-text">`) {
			title, _, _ := strings.Cut(section, "</h4>")
			t.Errorf("%s</h4> has no licence text", title)
		}
	}
	// The desktop's nine and the relay's five, and the two fonts.
	if components < 16 {
		t.Errorf("the licences page lists %d components", components)
	}
}

// Only the desktop app's source is available. The relay is a proprietary
// service, so the licences page says so and does not send its own licence to
// the desktop app's PolyForm Noncommercial licence, and no page offers its
// source or a relay of your own. Enterprise is
// announced, but only as coming, for companies, under licence: "run the relay
// on your own infrastructure" is that announcement, which is why these
// phrases stop short of "your own" alone.
func TestOnlyTheDesktopAppsSourceIsAvailable(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	page := pages["licences.html"]
	section := func(id, next string) string {
		from, to := strings.Index(page, `id="`+id+`"`), strings.Index(page, `id="`+next+`"`)
		if from < 0 || to < from {
			t.Fatalf("licences.html has no section %s before %s", id, next)
		}
		return page[from:to]
	}
	if s := section("flockdeck", "desktop"); !strings.Contains(s, "PolyForm Noncommercial licence") {
		t.Error("the licences page does not say Flockdeck is under the PolyForm Noncommercial licence")
	}
	if !strings.Contains(section("desktop", "relay"), `href="#flockdeck"`) {
		t.Error("Flockdeck's notices do not lead to its licence")
	}
	relay := section("relay", "website")
	if !strings.Contains(relay, "proprietary") || !strings.Contains(relay, "© 2026 Jim Wright") {
		t.Error("the licences page's relay section does not say it is proprietary, and whose it is")
	}
	if strings.Contains(relay, `href="#flockdeck"`) {
		t.Error("the licences page's relay section sends its own licence to Flockdeck's")
	}
	if !strings.Contains(section("relay", "website"), `href="#relay"`) {
		t.Error("the relay's notices do not lead to the relay's own licence")
	}
	for name, p := range pages {
		for _, claim := range []string{
			`href="https://github.com/Flockdeck/flockdeck-relay`, `href="https://github.com/Flockdeck/flockdeck-remote`,
			"run your own", "relay is open source", "relay of your own",
		} {
			if strings.Contains(p, claim) {
				t.Errorf("%s still has %s", name, claim)
			}
		}
	}
}

// The licences page is made from copies of this repository's LICENSE and
// THIRD-PARTY-NOTICES.md, because an embedded file cannot be one outside its
// package's directory. They must stay the same text, or the page would say
// something the releases do not. Line endings are set aside: a Windows
// checkout holds either with CRLF.
func TestLicenceCopiesAreTheOriginals(t *testing.T) {
	t.Parallel()
	for copied, original := range map[string]string{
		"licences/LICENSE":      "LICENSE",
		"licences/flockdeck.md": "THIRD-PARTY-NOTICES.md",
	} {
		c, err := assets.ReadFile("assets/" + copied)
		if err != nil {
			t.Fatal(err)
		}
		o, err := os.ReadFile(filepath.Join("..", "..", original))
		if err != nil {
			t.Fatal(err)
		}
		if string(siteout.LF(c)) != string(siteout.LF(o)) {
			t.Errorf("cmd/sitegen/assets/%s differs from %s; copy %s over it", copied, original, original)
		}
	}
}
