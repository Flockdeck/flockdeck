// Command sitegen writes the public site: the landing page, and beside it the
// privacy policy, the terms and the licences.
//
// The site is generated rather than written by hand so that what it claims
// about Flockdeck comes from the repository it is built in: the agents it
// names and the install line sit next to the code that makes them true. The
// help itself stays in the application, behind F1, where it is rendered with
// the real key bindings substituted into it.
//
// The markup and the stylesheet live beside this file as real .html and .css
// rather than as string constants in Go. They are long enough, and enough of
// what they do is visual, that editing them wants an editor that knows what
// they are; the few things that come from the repository are template actions.
// Every page draws its head, header and footer from layout.html.tmpl, so the
// fonts, the stylesheet and the footer's links are written once.
//
// The privacy policy and the terms are Markdown, rendered here, because they
// are prose that is edited as prose, a word at a time, by somebody reading it
// as a whole. The licences page is built from the notices files themselves,
// so that it says what the releases carry and cannot say anything else.
//
// The output is plain files with no build step, because the site is served as
// a container image built from a repository of its own:
//
//	go run ./cmd/sitegen -out ../flockdeck-site -release v1.2.3 -checksums checksums.txt
//
// -release is the release the install scripts install by default, the
// download section offers and the Releases page lists last, and -checksums that release's checksums.txt, from
// https://dl.flockdeck.ai/v1.2.3/checksums.txt, with its checksums.txt.sig
// beside it: the signature is checked against the release keys built into
// this program, the primary or the standby, before anything in the file is
// trusted. The SHA-256 of each archive is written into the scripts, which
// check the archive they download against it (see bake), and shown beside
// each file the download section lists (see release.go).
package main

import (
	"embed"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/jmwri/flockdeck/internal/selfupdate"
	"github.com/jmwri/flockdeck/internal/siteout"
)

// The install scripts are served from the site so the line a visitor copies is
// short and names the product's own domain. They are kept here rather than in
// the site's repository because they carry the archive names cmd/release
// writes, and the two should change in the same commit.
//
// assets/shots holds the pictures the site serves: now only the social card,
// og.png, which is drawn from assets/og.html.
//
// The icons, the fonts and the wordmark come from internal/brand, which the
// docs site serves too.
//
// assets/licences holds what the licences page is made of: this repository's
// LICENSE and THIRD-PARTY-NOTICES.md, which a test keeps the same as the
// originals at the top of the repository, and the notices of flockdeck-relay,
// copied from that repository. When its notices change, copy them over the
// ones here.
//
//go:embed assets/*.tmpl assets/*.md assets/site.css assets/site.js assets/install.sh assets/install.ps1 assets/shots/*.png assets/licences
var assets embed.FS

const (
	defaultRepo = "https://github.com/Flockdeck/flockdeck"
	// defaultModule stays on the old owner: it must match go.mod's own module
	// line exactly, which this repository has not renamed (unlike
	// flockdeck-remote), so `go install` from the site would resolve nothing
	// under a path that only the GitHub repository itself has moved to.
	defaultModule = "github.com/jmwri/flockdeck"
	defaultURL    = "https://flockdeck.ai"

	// downloadsURL is where releases are published, which the install
	// section's download buttons link to: scripts/publish-downloads.sh puts
	// the latest release's archives under /latest/ there.
	downloadsURL = "https://dl.flockdeck.ai"

	// sponsorURL is where the #sponsor section sends somebody who wants to
	// give something back: the GitHub Sponsors account .github/FUNDING.yml
	// names, which a test keeps this and the app's own link level with.
	sponsorURL = "https://github.com/sponsors/jmwri"
)

func main() {
	out := flag.String("out", "site", "`directory` to write the site into")
	repo := flag.String("repo", defaultRepo, "`url` of the source repository")
	module := flag.String("module", defaultModule, "`path` the module is installed from")
	url := flag.String("url", defaultURL, "`address` the site is served from, which the install lines name")
	version := flag.String("release", "", "the release the install scripts install by default and the page offers, such as v1.2.3 (`version`)")
	sums := flag.String("checksums", "", "`path` to that release's checksums.txt, with its checksums.txt.sig beside it")
	notes := flag.String("notes", "docs/releases", "`directory` of the release notes, in a checkout with the releases' tags")
	flag.Parse()

	rel, err := readRelease(*version, *sums, *repo, selfupdate.TrustedKeys())
	if err == nil {
		rel.Notes, err = loadNotes(*notes, rel.Version, gitTags{dir: *notes})
	}
	if err == nil {
		err = run(*out, *repo, *module, *url, rel)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sitegen:", err)
		os.Exit(1)
	}
}

func run(out, repo, module, url string, rel release) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return fmt.Errorf("create the output directory: %w", err)
	}

	// The template appends "/install.sh" and the like to both addresses, and
	// "@latest" to the module path, so a slash given at the end of any of them
	// would print a doubled one into an install line, or a go install line go
	// does not accept.
	s := site{Repo: strings.TrimRight(repo, "/"), Module: strings.TrimRight(module, "/"), URL: strings.TrimRight(url, "/"), Downloads: downloadsURL, Sponsor: sponsorURL, Release: rel}
	sponsors, err := loadSponsors()
	if err != nil {
		return err
	}
	s.Sponsors = sponsors

	// Every file but the pages is gathered first: the pages link the assets by
	// their fingerprinted names, which are known only once the assets are.
	files, binary, names, err := staticFiles(rel)
	if err != nil {
		return err
	}

	pageFiles, err := render(s, names)
	if err != nil {
		return err
	}
	if files["releases.atom"], err = releasesFeed(s.URL, rel.Notes); err != nil {
		return fmt.Errorf("write the releases feed: %w", err)
	}
	for name, body := range pageFiles {
		files[name] = siteout.LF(body)
	}
	for name, body := range binary {
		files[name] = body
	}

	// What the pages being replaced link is read before they are.
	previous, err := linked(out)
	if err != nil {
		return err
	}
	written := map[string]bool{}
	for plain, body := range files {
		name := plain
		if hashed, ok := names[plain]; ok {
			name = hashed
		}
		if err := siteout.Write(out, name, body); err != nil {
			return err
		}
		written[name] = true
	}
	if err := prune(out, names, written, previous); err != nil {
		return err
	}

	fmt.Printf("wrote the site to %s\n", out)
	return nil
}
