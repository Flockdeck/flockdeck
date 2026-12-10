// Package selfupdate keeps a running Flockdeck up to date from its releases,
// published at dl.flockdeck.ai (Site) and mirrored on GitHub.
//
// The work is split into three steps that are deliberately kept apart, because
// the application can afford to do the first two at any time and can only ever
// do the third at a moment of the user's choosing:
//
//   - LatestFromSite asks what the latest release is, and Newer says whether
//     it is one to move to; an untagged local build never has one.
//   - Stage downloads it, checks it against the published SHA-256, signed by
//     the release key whether it comes from the site or from GitHub, and
//     unpacks the binary into the state directory. Nothing about the
//     installation has changed yet.
//   - Apply swaps the staged binary into place. This is the only step that
//     touches the installed program, and it is never done under a running
//     session: panes hold live agents, and replacing the binary beneath them
//     to save a restart would cost far more work than it saved.
//
// Staging is recorded on disk, so an update downloaded in one run is still
// there to be applied by the next, and a half-finished download is never
// mistaken for a finished one.
package selfupdate

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
)

// Repo is the repository releases are read from, as owner/name.
const Repo = "Flockdeck/flockdeck"

// binaryName is what the binary is called inside a release archive.
var binaryName = func() string {
	if runtime.GOOS == "windows" {
		return "flockdeck.exe"
	}
	return "flockdeck"
}()

// Companion is another program a release may carry that is installed beside
// the main one, or "" for none: the IDE's window. It is replaced only where it
// is installed already, and set before anything is staged.
var Companion string

// ErrNoAsset is returned when a release carries nothing built for this
// platform, which is what a partly-uploaded release looks like from here.
var ErrNoAsset = errors.New("this release has no build for this platform")

// Asset is one file attached to a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Release is a published release, reduced to what an update needs.
type Release struct {
	Version string  `json:"tag_name"`
	Notes   string  `json:"body"`
	URL     string  `json:"html_url"`
	Draft   bool    `json:"draft"`
	Pre     bool    `json:"prerelease"`
	Assets  []Asset `json:"assets"`

	// A release read from the site (latestFromSite) has these as well, and
	// one read from GitHub's API has none of them: fetchSum finds the
	// signature of its checksums.txt among its Assets instead.
	sumsSig string            // checksums.txt.sig, which checksums.txt must pass
	sums    map[string]string // each file's SHA-256, from the signed manifest; nil for GitHub's API
	mirror  *Release          // the same release on GitHub, if the site fails
}

// Pending is an update that has been downloaded, checked and unpacked, and is
// waiting for a restart to be applied.
type Pending struct {
	Version string    `json:"version"`
	Binary  string    `json:"binary"`
	Notes   string    `json:"notes,omitempty"`
	URL     string    `json:"url,omitempty"`
	Staged  time.Time `json:"staged"`
	// Companion is the staged Companion, when the release has one.
	Companion string `json:"companion,omitempty"`
}

// assetFor picks the archive built for this platform. The name is the contract
// with cmd/release, which writes flockdeck_<version>_<os>_<arch>.<ext>, .zip
// for Windows and .tar.gz for the rest.
//
// The extension is part of the match. Linux releases carry a .deb and a .rpm
// named the same way beside the archive, and they sort ahead of it: matched on
// the platform alone, the .deb was downloaded, passed its checksum, and failed
// to unpack as a tar.gz, so no Linux copy could update.
func (r *Release) assetFor(goos, goarch string) (Asset, bool) {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	suffix := fmt.Sprintf("_%s_%s%s", goos, goarch, ext)
	for _, a := range r.Assets {
		if strings.HasSuffix(a.Name, suffix) {
			return a, true
		}
	}
	return Asset{}, false
}

func (r *Release) checksums() (Asset, bool) { return r.asset(sumsName) }

// asset is the file of the release called name.
func (r *Release) asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}
