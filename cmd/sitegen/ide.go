package main

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// The IDE is released separately from the old desktop app, under ide-v* tags,
// by .github/workflows/ide-release.yml. Every one of those releases is a GitHub
// pre-release and never the latest, and none goes to dl.flockdeck.ai, so the
// old app's updater and the site's /latest/ buttons keep naming the old app.
// The site's #ide section links that one release's files on GitHub by their
// full, versioned names instead, and shows each file's SHA-256 from its signed
// checksums.txt.
//
//	go run ./cmd/sitegen ... -ide-release ide-v0.1.0-rc.1 -ide-checksums ide-checksums.txt
//
// Both flags are optional together: without them the page has no #ide section.

// ideVersion is what an IDE release's tag looks like.
var ideVersion = regexp.MustCompile(`^ide-v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

// ideFile is one file of an IDE release the page offers.
type ideFile struct {
	// Suffix is the file's name after "flockdeck_<version>_", as
	// ide/build/pack and the release workflow name it.
	Suffix string
	Label  string
	// Name and Sum are filled in for a release: the file's full name and its
	// SHA-256.
	Name, Sum string
}

// ideSystem is the files offered for one operating system, and what to know
// before opening them.
type ideSystem struct {
	ID, Name string
	Files    []ideFile
}

// ideSystems are the files the #ide section offers, by system. The macOS
// tar.gz files are what the updater takes; the zip files are the ones made to
// download by hand (see ide/build/pack), so the page offers those.
var ideSystems = []ideSystem{
	{ID: "windows", Name: "Windows", Files: []ideFile{
		{Suffix: "windows_installer.exe", Label: "Installer (x64 and Arm)"},
		{Suffix: "windows_amd64.zip", Label: "Zip (x64)"},
		{Suffix: "windows_arm64.zip", Label: "Zip (Arm)"},
	}},
	{ID: "macos", Name: "macOS", Files: []ideFile{
		{Suffix: "darwin_arm64.zip", Label: "Apple silicon"},
		{Suffix: "darwin_amd64.zip", Label: "Intel"},
	}},
	{ID: "linux", Name: "Linux", Files: []ideFile{
		{Suffix: "linux_amd64.deb", Label: ".deb (x64)"},
		{Suffix: "linux_arm64.deb", Label: ".deb (Arm)"},
		{Suffix: "linux_amd64.rpm", Label: ".rpm (x64)"},
		{Suffix: "linux_arm64.rpm", Label: ".rpm (Arm)"},
		{Suffix: "linux_amd64.tar.gz", Label: ".tar.gz (x64)"},
		{Suffix: "linux_arm64.tar.gz", Label: ".tar.gz (Arm)"},
	}},
}

// ideRelease is the IDE release the #ide section offers.
type ideRelease struct {
	Version string
	// Base is where the release's files are downloaded from, without a slash
	// at the end: its GitHub release.
	Base    string
	Systems []ideSystem
}

// Candidate says the release is a release candidate, such as ide-v0.1.0-rc.1.
func (r *ideRelease) Candidate() bool {
	_, pre, _ := strings.Cut(r.Version, "-v")
	_, pre, ok := strings.Cut(pre, "-")
	return ok && strings.HasPrefix(pre, "rc")
}

// Prerelease says the version has a pre-release part of any kind.
func (r *ideRelease) Prerelease() bool {
	return strings.Count(r.Version, "-") > 1
}

// readIDERelease is the IDE release version, with the checksums the
// checksums.txt at path gives its files, once the signature beside it at
// path+".sig" is found to be one of keys'. It is nil when neither is given.
// The IDE's releases are signed with the same release keys as the old app's.
func readIDERelease(version, path, repo string, keys []ed25519.PublicKey) (*ideRelease, error) {
	if version == "" && path == "" {
		return nil, nil
	}
	if version == "" || path == "" {
		return nil, errors.New("-ide-release and -ide-checksums go together: the IDE release's tag, and its checksums.txt with checksums.txt.sig beside it, from " + strings.TrimRight(repo, "/") + "/releases/tag/<tag>")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the IDE checksums: %w", err)
	}
	sig, err := os.ReadFile(path + ".sig")
	if err != nil {
		return nil, fmt.Errorf("read the IDE checksums' signature: %w; download checksums.txt.sig from the %s release and put it beside them", err, version)
	}
	if err := selfupdate.VerifyAny(keys, body, sig); err != nil {
		return nil, fmt.Errorf("%s.sig: %w, so the checksums are not the IDE release's", path, err)
	}
	return parseIDERelease(version, body, repo)
}

// parseIDERelease reads a checksums.txt and fails unless it gives every file
// the #ide section offers a SHA-256.
func parseIDERelease(version string, sums []byte, repo string) (*ideRelease, error) {
	if !ideVersion.MatchString(version) {
		return nil, fmt.Errorf("-ide-release %q is not an IDE release's tag, such as ide-v0.1.0", version)
	}
	got := map[string]string{}
	for _, line := range strings.Split(string(lf(sums)), "\n") {
		if f := strings.Fields(line); len(f) == 2 && sha256Hex.MatchString(f[0]) {
			got[f[1]] = f[0]
		}
	}
	rel := &ideRelease{Version: version, Base: strings.TrimRight(repo, "/") + "/releases/download/" + version}
	for _, s := range ideSystems {
		files := make([]ideFile, len(s.Files))
		for i, f := range s.Files {
			f.Name = "flockdeck_" + version + "_" + f.Suffix
			if f.Sum = got[f.Name]; f.Sum == "" {
				return nil, fmt.Errorf("the IDE checksums give no SHA-256 for %s: are they %s's?", f.Name, version)
			}
			files[i] = f
		}
		s.Files = files
		rel.Systems = append(rel.Systems, s)
	}
	return rel, nil
}
