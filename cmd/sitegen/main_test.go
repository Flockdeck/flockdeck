package main

import (
	"html"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/siteout"
)

// generate writes the site into a temporary directory and returns every page
// in it, by the name of its file.
func generate(t *testing.T) (dir string, pages map[string]string) {
	t.Helper()
	return generateFor(t, testRelease())
}

// generateFor is generate for the release rel.
func generateFor(t *testing.T, rel release) (dir string, pages map[string]string) {
	t.Helper()
	dir = t.TempDir()
	if err := run(dir, defaultRepo, defaultModule, defaultURL, rel); err != nil {
		t.Fatalf("run: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	pages = map[string]string{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		pages[e.Name()] = string(b)
	}
	return dir, pages
}

// home writes the site and returns the landing page.
func home(t *testing.T) (dir, page string) {
	t.Helper()
	dir, pages := generate(t)
	return dir, pages["index.html"]
}

// servedAs is the name the site wrote plain under: the one file in its folder
// that is plain with a fingerprint before the extension.
func servedAs(t *testing.T, dir, plain string) string {
	t.Helper()
	ext := filepath.Ext(plain)
	matches, err := filepath.Glob(filepath.Join(dir, filepath.FromSlash(strings.TrimSuffix(plain, ext))+".*"+ext))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, m := range matches {
		rel, err := filepath.Rel(dir, m)
		if err != nil {
			t.Fatal(err)
		}
		if rel = filepath.ToSlash(rel); siteout.HashedName.MatchString(rel) {
			found = append(found, rel)
		}
	}
	if len(found) != 1 {
		t.Fatalf("the site holds %d fingerprinted copies of %s (%v); it should hold one", len(found), plain, found)
	}
	return found[0]
}

var (
	idAttr     = regexp.MustCompile(`\sid="([^"]+)"`)
	imgTag     = regexp.MustCompile(`<img\s[^>]*>`)
	ariaRef    = regexp.MustCompile(`\s(?:aria-controls|aria-labelledby)="([^"]+)"`)
	urlAttr    = regexp.MustCompile(`\s(?:src|href)="([^"]*)"`)
	srcsetAttr = regexp.MustCompile(`\ssrcset="([^"]+)"`)
	cssURL     = regexp.MustCompile(`url\(\s*["']?([^"')]+)`)
	// fetchTag is every element a browser fetches something for.
	fetchTag  = regexp.MustCompile(`(?is)<(?:script|img|link|iframe|source|video|audio|embed|object|track)\b[^>]*>`)
	fetchAttr = regexp.MustCompile(`(?i)\s(?:src|href|srcset|data|poster)="([^"]*)"`)
	// elsewhere is an address on another site: one with a scheme, or one
	// that starts with the network path "//".
	elsewhere = regexp.MustCompile(`(?i)^\s*(?:[a-z][a-z0-9+.-]*:|//)`)
)

// Every page is written, each under its own title, description and address,
// which is what a search result or a shared link shows of it.
func TestEveryPageIsWritten(t *testing.T) {
	t.Parallel()
	_, got := generate(t)
	seen := map[string]bool{}
	for _, p := range pages {
		name := p.Path
		if name == "" {
			name = "index.html"
		}
		page, ok := got[name]
		if !ok {
			t.Errorf("%s was not written", name)
			continue
		}
		for _, want := range []string{
			"<title>" + html.EscapeString(p.Title) + "</title>",
			`<meta name="description" content="` + html.EscapeString(p.Description) + `">`,
			`<link rel="canonical" href="` + defaultURL + "/" + p.Path + `">`,
		} {
			if !strings.Contains(page, want) {
				t.Errorf("%s has no %s", name, want)
			}
		}
		for _, s := range []string{p.Title, p.Description} {
			if seen[s] {
				t.Errorf("%s shares %q with another page", name, s)
			}
			seen[s] = true
		}
	}
	// The policy and the terms say when they last changed, which is how a
	// reader who has read them before knows whether to read them again.
	for _, name := range []string{"privacy.html", "terms.html"} {
		if !strings.Contains(got[name], "Last updated: ") {
			t.Errorf("%s does not say when it was last updated", name)
		}
	}
}

// The pages are written by hand in templates, so nothing but a test notices
// an anchor that points nowhere or an id used twice; and the pages link one
// another, so a link to a section of another page has to find it there.
func TestPageReferencesResolve(t *testing.T) {
	t.Parallel()
	dir, pages := generate(t)

	ids := map[string]map[string]bool{}
	for name, page := range pages {
		ids[name] = map[string]bool{}
		for _, m := range idAttr.FindAllStringSubmatch(page, -1) {
			if ids[name][m[1]] {
				t.Errorf("%s: id %q is used twice", name, m[1])
			}
			ids[name][m[1]] = true
		}
	}
	for name, page := range pages {
		for _, m := range ariaRef.FindAllStringSubmatch(page, -1) {
			if !ids[name][m[1]] {
				t.Errorf("%s: %q refers to an element the page does not have", name, strings.TrimSpace(m[0]))
			}
		}
		// A relative address is a file the site has to ship, and so is every
		// candidate a srcset offers.
		refs := []string{}
		for _, m := range urlAttr.FindAllStringSubmatch(page, -1) {
			refs = append(refs, html.UnescapeString(m[1]))
		}
		for _, m := range srcsetAttr.FindAllStringSubmatch(page, -1) {
			for _, cand := range strings.Split(m[1], ",") {
				refs = append(refs, strings.Fields(cand)[0])
			}
		}
		for _, ref := range refs {
			if elsewhere.MatchString(ref) {
				continue
			}
			file, frag, _ := strings.Cut(ref, "#")
			target := name
			switch file {
			case "":
			case "./":
				target = "index.html"
			default:
				target = file
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file))); err != nil {
					t.Errorf("%s links %s, which the site does not contain", name, file)
					continue
				}
			}
			if frag == "" {
				continue
			}
			if targetIDs, ok := ids[target]; ok && !targetIDs[frag] {
				t.Errorf("%s links %s, but %s has no element with the id %q", name, ref, target, frag)
			}
		}
	}

	// And what the stylesheet asks for: the fonts.
	css, err := os.ReadFile(filepath.Join(dir, servedAs(t, dir, "site.css")))
	if err != nil {
		t.Fatal(err)
	}
	fonts := 0
	for _, m := range cssURL.FindAllStringSubmatch(string(css), -1) {
		if elsewhere.MatchString(m[1]) {
			continue // TestNoPageRequestsAnotherOrigin says so
		}
		fonts++
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(m[1]))); err != nil {
			t.Errorf("site.css asks for %s, which the site does not contain", m[1])
		}
	}
	if fonts < 2 {
		t.Errorf("site.css asks for %d files of its own; it should serve both fonts", fonts)
	}
}

// The site's content policy (its nginx.conf) allows script from the site's own
// host alone, with no hashes, so no page may run an inline script: one would
// be refused and the page would lose it. JSON-LD is data, not script. Every
// script a page loads is a file the site serves.
func TestNoPageRunsAnInlineScript(t *testing.T) {
	t.Parallel()
	dir, pages := generate(t)
	tag := regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script\s*>`)
	src := regexp.MustCompile(`\ssrc="([^"]+)"`)
	loaded := 0
	for name, page := range pages {
		for _, m := range tag.FindAllStringSubmatch(page, -1) {
			if strings.Contains(m[1], `type="application/ld+json"`) {
				continue
			}
			s := src.FindStringSubmatch(m[1])
			if s == nil || strings.TrimSpace(m[2]) != "" {
				t.Errorf("%s runs an inline script: %.80q", name, m[0])
				continue
			}
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(s[1]))); err != nil {
				t.Errorf("%s loads %s, which the site does not contain", name, s[1])
			}
			loaded++
		}
	}
	if loaded == 0 {
		t.Error("no page loads site.js")
	}
	if got := servedAs(t, dir, "site.js"); !strings.Contains(pages["index.html"], `src="`+got+`"`) {
		t.Errorf("index.html does not load %s", got)
	}
}

// The privacy policy says the site loads nothing from anyone else, and a
// font service, a script from a CDN or a stylesheet from another host would
// each tell that host of every visit. A link to another site is fine: nothing
// is fetched until somebody follows it.
func TestNoPageRequestsAnotherOrigin(t *testing.T) {
	t.Parallel()
	dir, pages := generate(t)
	css, err := os.ReadFile(filepath.Join(dir, servedAs(t, dir, "site.css")))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"site.css": string(css)}
	for name, page := range pages {
		files[name] = page
	}
	for name, body := range files {
		for _, host := range []string{"googleapis", "gstatic"} {
			if strings.Contains(body, host) {
				t.Errorf("%s names %s", name, host)
			}
		}
	}
	for name, page := range pages {
		for _, tag := range fetchTag.FindAllString(page, -1) {
			// A canonical address names the page; nothing fetches it.
			if strings.Contains(tag, `rel="canonical"`) {
				continue
			}
			for _, m := range fetchAttr.FindAllStringSubmatch(tag, -1) {
				for _, cand := range strings.Split(m[1], ",") {
					if elsewhere.MatchString(cand) && !strings.HasPrefix(strings.TrimSpace(cand), "data:") {
						t.Errorf("%s fetches from another site: %s", name, tag)
					}
				}
			}
		}
	}
	for _, m := range cssURL.FindAllStringSubmatch(string(css), -1) {
		if elsewhere.MatchString(m[1]) && !strings.HasPrefix(m[1], "data:") {
			t.Errorf("site.css fetches %s", m[1])
		}
	}
	if strings.Contains(string(css), "@import") {
		t.Error("site.css imports another stylesheet")
	}
}

// Every page ends with the same footer: who made it, under what licence, and
// the way to the privacy policy, the terms and the licences.
func TestEveryPageHasTheFooter(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	for name, page := range pages {
		at := strings.Index(page, "<footer")
		if at < 0 {
			t.Errorf("%s has no footer", name)
			continue
		}
		foot := page[at:]
		for _, want := range []string{
			"© 2026 Jim Wright",
			"Flockdeck is free, with its source available for noncommercial use.",
			`href="privacy.html"`, `href="terms.html"`, `href="licences.html"`,
			`#install"`, `#remote"`, `#faq"`, `#sponsor"`,
			`href="releases.html"`,
			`href="` + defaultRepo + `"`,
			`href="` + defaultRepo + `/blob/main/LICENSE"`,
		} {
			if !strings.Contains(foot, want) {
				t.Errorf("%s's footer has no %s", name, want)
			}
		}
	}
}

// latestArchives are the files scripts/publish-downloads.sh puts under
// /latest/ on dl.flockdeck.ai, one for each platform a release is built for,
// with what the install section calls each one.
var latestArchives = map[string]string{
	"flockdeck_windows_amd64.zip":  "Windows (x64)",
	"flockdeck_windows_arm64.zip":  "Windows (Arm)",
	"flockdeck_darwin_arm64.zip":   "macOS (Apple silicon)",
	"flockdeck_darwin_amd64.zip":   "macOS (Intel)",
	"flockdeck_linux_amd64.tar.gz": "Linux (x64)",
	"flockdeck_linux_arm64.tar.gz": "Linux (Arm)",

	// The formats beside the archives: the Windows installer, one file for
	// both architectures, and the Linux packages.
	"flockdeck_windows-installer.exe": "Windows installer (x64 and Arm)",
	"flockdeck_linux_amd64.deb":       "Linux .deb (x64)",
	"flockdeck_linux_arm64.deb":       "Linux .deb (Arm)",
	"flockdeck_linux_amd64.rpm":       "Linux .rpm (x64)",
	"flockdeck_linux_arm64.rpm":       "Linux .rpm (Arm)",
}

var (
	downloadLink = regexp.MustCompile(`(?s)<a\s[^>]*\bclass="[^"]*\bdl\b[^"]*"[^>]*>(.*?)</a>`)
	anyTag       = regexp.MustCompile(`<[^>]+>`)
)

// Every download button is a link to one of the latest release's archives,
// under the name the publishing script gives it, and every archive has one: a
// button naming a file the script does not upload is a download that fails for
// everybody who presses it.
func TestDownloadButtonsNameTheLatestArchives(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "publish-downloads.sh"))
	if err != nil {
		t.Fatal(err)
	}
	// cmd/release names an archive flockdeck_<version>_<os>_<arch>.<ext>, and
	// the script uploads it to /latest/ with the version taken out.
	const upload = `"latest/flockdeck_${name#flockdeck_"$version"_}"`
	if !strings.Contains(string(script), upload) {
		t.Fatalf("scripts/publish-downloads.sh no longer uploads the archives as %s; bring latestArchives and the buttons into line with what it does", upload)
	}
	for _, p := range licencePlatforms {
		// macOS has a zip made to download by hand beside the updater's
		// tar.gz (ide/build/pack), and the page offers that.
		ext := ".tar.gz"
		if p.OS == "windows" || p.OS == "darwin" {
			ext = ".zip"
		}
		if _, ok := latestArchives["flockdeck_"+p.OS+"_"+p.Arch+ext]; !ok {
			t.Errorf("latestArchives has no archive for %s/%s", p.OS, p.Arch)
		}
	}

	_, page := home(t)
	const base = "https://dl.flockdeck.ai/latest/"
	seen := map[string]bool{}
	for _, m := range downloadLink.FindAllStringSubmatch(page, -1) {
		href := urlAttr.FindStringSubmatch(m[0])
		if href == nil {
			t.Errorf("download button %s has no href", m[0])
			continue
		}
		name, ok := strings.CutPrefix(html.UnescapeString(href[1]), base)
		if !ok {
			t.Errorf("download button %s is not under %s", href[1], base)
			continue
		}
		label, ok := latestArchives[name]
		if !ok {
			t.Errorf("download button %s names %s, which scripts/publish-downloads.sh does not upload", href[1], name)
			continue
		}
		if seen[name] {
			t.Errorf("%s has two download buttons", name)
		}
		seen[name] = true
		if text := strings.TrimSpace(html.UnescapeString(anyTag.ReplaceAllString(m[1], ""))); !strings.HasSuffix(text, label) {
			t.Errorf("the button for %s reads %q, not %q", name, text, label)
		}
	}
	for name := range latestArchives {
		if !seen[name] {
			t.Errorf("the install section has no download button for %s", name)
		}
	}
}

// The install section offers every format a release ships, under the right
// system, and says only what is true of each: the Windows installer
// installs for one user (ide/build/windows), the packages come from apt or
// dnf, and none of them is checked as it runs, so the checksum in the
// release's signed checksums.txt is where to look. Nor does it call the install scripts "installers", which would name two things.
func TestInstallSectionOffersEveryFormat(t *testing.T) {
	t.Parallel()
	_, page := home(t)
	start := strings.Index(page, `id="install"`)
	end := strings.Index(page, `id="faq"`)
	if start < 0 || end < start {
		t.Fatal("the page has no install section before its FAQ")
	}
	install := page[start:end]

	windows := install[strings.Index(install, `id="os-windows"`):]
	windows = windows[:strings.Index(windows, `</ul>`)]
	if !strings.Contains(windows, `latest/flockdeck_windows-installer.exe"`) {
		t.Error("the Windows downloads do not offer the installer")
	}
	unix := install[strings.Index(install, `id="os-unix"`):strings.Index(install, `id="os-windows"`)]
	for _, name := range []string{"linux_amd64.deb", "linux_arm64.deb", "linux_amd64.rpm", "linux_arm64.rpm"} {
		if !strings.Contains(unix, `latest/flockdeck_`+name+`"`) {
			t.Errorf("the macOS and Linux downloads do not offer %s", name)
		}
	}

	text := html.UnescapeString(anyTag.ReplaceAllString(install, ""))
	text = strings.Join(strings.Fields(text), " ")
	for _, want := range []string{
		"with no administrator prompt",
		`%LOCALAPPDATA%\Programs\Flockdeck IDE`,
		"sudo apt install ./flockdeck_linux_amd64.deb",
		"sudo dnf install ./flockdeck_linux_amd64.rpm",
		"GTK 4 and WebKitGTK",
		"compare it with that release's checksums.txt, which the checksums.txt.sig beside it signs",
		"The install scripts above leave no download mark",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the install section does not say %q", want)
		}
	}
	for _, stale := range []string{"The installers above", "The installer checks", "the installer downloaded"} {
		if strings.Contains(text, stale) {
			t.Errorf("the install section still says %q, which now reads as the Windows installer", stale)
		}
	}
}

// A keyboard or screen-reader user reaches each page's content without going
// through every link in its header first: the first link in every page's
// body skips to the page's <main>, which has the id it names.
func TestEveryPageStartsWithASkipLink(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	firstLink := regexp.MustCompile(`<a\s[^>]*>`)
	mainTag := regexp.MustCompile(`<main\s[^>]*\bid="main"`)
	for name, page := range pages {
		at := strings.Index(page, "<body")
		if at < 0 {
			t.Errorf("%s has no body", name)
			continue
		}
		if got := firstLink.FindString(page[at:]); got != `<a class="skip" href="#main">` {
			t.Errorf("%s's first link is %s, not the skip link", name, got)
		}
		if !mainTag.MatchString(page) {
			t.Errorf("%s has no <main id=\"main\"> for the skip link to go to", name)
		}
	}
}

// licencePlatforms are the platforms a release is built for, as
// .github/workflows/release.yml builds them.
var licencePlatforms = []struct{ OS, Arch string }{
	{"linux", "amd64"}, {"linux", "arm64"},
	{"darwin", "amd64"}, {"darwin", "arm64"},
	{"windows", "amd64"}, {"windows", "arm64"},
}

// pricePromises are the ways a sentence can promise what something will cost
// from now on.
var pricePromises = []string{
	"stays free", "stay free", "remains free", "remain free", "always free", "always be free",
	"free forever", "free for ever", "free for good", "free for life", "never commits you to paying",
}

// An address given with a trailing slash must not put a doubled one into the
// lines a visitor pastes into a terminal, or into any page's links.
func TestTrailingSlashIsNotDoubled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := run(dir, defaultRepo+"/", defaultModule+"/", defaultURL+"/", testRelease()); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, name := range []string{"index.html", "privacy.html", "terms.html", "licences.html"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, base := range []string{defaultURL, defaultRepo} {
			if strings.Contains(string(b), base+"//") {
				t.Errorf("%s writes %s// into an address", name, base)
			}
		}
		// `go install path/@latest` is not a command go accepts.
		if strings.Contains(string(b), defaultModule+"/@latest") {
			t.Errorf("%s writes %s/@latest into the go install line", name, defaultModule)
		}
	}
}

// Every picture needs words for a reader who cannot see it, and a size, so
// that the page does not jump about as each one arrives.
func TestImagesHaveTextAndSize(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	for name, page := range pages {
		for _, img := range imgTag.FindAllString(page, -1) {
			for _, attr := range []string{` alt="`, ` width="`, ` height="`} {
				if !strings.Contains(img, attr) {
					t.Errorf("%s: %s has no%s…\"", name, img, strings.TrimSuffix(attr, `"`))
				}
			}
		}
	}
}

// Every screenshot is offered at two sizes, and the page has to describe them
// truthfully: a srcset width that is not the file's own has the browser choose
// the wrong one, and a width and height out of proportion to the picture
// reserve the wrong space for it while it loads. Every capture shipped is on
// the page, bar the social card, which is the page's metadata rather than a
// picture on it.
func TestShotsAreOfferedAtBothSizes(t *testing.T) {
	t.Parallel()
	dir, page := home(t)
	offered := map[string]bool{}
	for _, img := range imgTag.FindAllString(page, -1) {
		set := srcsetAttr.FindStringSubmatch(img)
		if set == nil {
			continue
		}
		for _, attr := range []string{` sizes="`, ` loading="lazy"`} {
			if !strings.Contains(img, attr) {
				t.Errorf("%s has no%s", img, strings.TrimSuffix(attr, `"`))
			}
		}
		w, h := intAttr(img, widthAttr), intAttr(img, heightAttr)
		cands := strings.Split(set[1], ",")
		if len(cands) < 2 {
			t.Errorf("%s offers only one size", img)
		}
		for _, cand := range cands {
			f := strings.Fields(cand)
			if len(f) != 2 || !strings.HasSuffix(f[1], "w") {
				t.Errorf("srcset candidate %q is not a file and a width", cand)
				continue
			}
			offered[f[0]] = true
			want, _ := strconv.Atoi(strings.TrimSuffix(f[1], "w"))
			file, err := os.Open(filepath.Join(dir, f[0]))
			if err != nil {
				continue // TestPageReferencesResolve says so
			}
			cfg, err := png.DecodeConfig(file)
			file.Close()
			if err != nil {
				t.Errorf("%s: %v", f[0], err)
				continue
			}
			if cfg.Width != want {
				t.Errorf("%s is %dpx wide, but the srcset calls it %dw", f[0], cfg.Width, want)
			}
			// The same shape as the width and height given, to a pixel.
			if d := cfg.Height*w - cfg.Width*h; d > w || d < -w {
				t.Errorf("%s is %dx%d, out of proportion to the width %d and height %d given for it", f[0], cfg.Width, cfg.Height, w, h)
			}
		}
	}
	shots, err := assets.ReadDir("assets/shots")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range shots {
		if e.Name() != "og.png" && !offered[servedAs(t, dir, e.Name())] {
			t.Errorf("assets/shots/%s is shipped, but no picture on the page offers it", e.Name())
		}
	}
}

var (
	widthAttr  = regexp.MustCompile(`\swidth="(\d+)"`)
	heightAttr = regexp.MustCompile(`\sheight="(\d+)"`)
)

// intAttr is the number an attribute holds, or 0.
func intAttr(tag string, attr *regexp.Regexp) int {
	m := attr.FindStringSubmatch(tag)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// The installers are what a visitor pipes straight into a shell, so a syntax
// slip in either reaches every machine that runs the one-liner. dash is the
// strict POSIX shell `curl … | sh` gets on Debian and Ubuntu; PowerShell's own
// parser reads install.ps1 without running it. Either half is skipped where
// its shell is absent.
func TestInstallScriptsParse(t *testing.T) {
	t.Parallel()
	dir, _ := generate(t)

	t.Run("install.sh", func(t *testing.T) {
		sh, err := exec.LookPath("dash")
		if err != nil {
			if sh, err = exec.LookPath("sh"); err != nil {
				t.Skip("no sh to parse it with")
			}
		}
		out, err := exec.Command(sh, "-n", filepath.Join(dir, "install.sh")).CombinedOutput()
		if err != nil {
			t.Errorf("%s -n install.sh: %v\n%s", filepath.Base(sh), err, out)
		}
	})

	t.Run("install.ps1", func(t *testing.T) {
		ps, err := exec.LookPath("pwsh")
		if err != nil {
			if ps, err = exec.LookPath("powershell"); err != nil {
				t.Skip("no PowerShell to parse it with")
			}
		}
		path := strings.ReplaceAll(filepath.Join(dir, "install.ps1"), "'", "''")
		script := "$errs = $null; " +
			"[void][System.Management.Automation.Language.Parser]::ParseFile('" + path + "', [ref]$null, [ref]$errs); " +
			"if ($errs) { $errs | ForEach-Object { $_.ToString() }; exit 1 }"
		out, err := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
		if err != nil {
			t.Errorf("parsing install.ps1: %v\n%s", err, out)
		}
	})
}
