package main

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jmwri/flockdeck/internal/selfupdate"
	"github.com/jmwri/flockdeck/internal/siteout"
)

// release is the release the install scripts are generated for and the
// download section offers.
type release struct {
	Version string
	// Sums are the SHA-256 of each of the release's files by the file's name.
	Sums map[string]string
	// Base is where the release's files are downloaded from, without a slash
	// at the end: its GitHub release.
	Base string
	// Systems are the files the download section offers, with their names,
	// sums and addresses filled in.
	Systems []ideSystem
	// Notes are the notes of this release and every one before it, newest
	// first, for the Releases page and its feed (see notes.go).
	Notes []published
}

// Latest is the newest release with notes, which the home page says is new;
// nil when there are none.
func (r release) Latest() *published {
	if len(r.Notes) == 0 {
		return nil
	}
	return &r.Notes[0]
}

// Candidate says the release is a release candidate, such as v1.0.0-rc.1.
func (r release) Candidate() bool {
	_, pre, ok := strings.Cut(r.Version, "-")
	return ok && strings.HasPrefix(pre, "rc")
}

// Prerelease says the version has a pre-release part of any kind.
func (r release) Prerelease() bool {
	return strings.Contains(r.Version, "-")
}

// releaseVersion is what a release's tag looks like. It is written into both
// scripts inside quotes, so nothing that could end them gets through.
var releaseVersion = regexp.MustCompile(`^v[1-9][0-9]*\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

// sha256Hex is a SHA-256 as checksums.txt gives it.
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// archives are the archives of version the install scripts download.
func archives(version string) []string {
	var names []string
	for _, p := range selfupdate.Platforms {
		names = append(names, selfupdate.ArchiveName(version, p.OS, p.Arch))
	}
	return names
}

// readRelease is the release version, with the checksums the checksums.txt
// at path gives its files, once the signature beside it at path+".sig" is
// found to be one of keys': keys are this build's trusted release keys, the
// primary and the standby (selfupdate.TrustedKeys).
//
// Neither the version nor the checksums may be left out. Without them the
// scripts would have nothing to check an archive against but a checksums.txt
// fetched from wherever the archive came from, and whoever could replace the
// one there could replace the other with it.
//
// The signature is checked here rather than left to whoever runs this. These
// checksums are what every install from the site trusts in place of anything
// it downloads, and a step done by hand is a step that can be skipped.
func readRelease(version, path, repo string, keys []ed25519.PublicKey) (release, error) {
	if version == "" || path == "" {
		return release{}, errors.New("-release and -checksums are both required: the install scripts check the archive they install against the SHA-256 that release's checksums.txt gives it, written into them here; download it from " + downloadsURL + "/<version>/checksums.txt, with checksums.txt.sig beside it")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return release{}, fmt.Errorf("read the checksums: %w", err)
	}
	sig, err := os.ReadFile(path + ".sig")
	if err != nil {
		return release{}, fmt.Errorf("read the checksums' signature: %w; download checksums.txt.sig from %s/%s/ and put it beside them", err, downloadsURL, version)
	}
	if err := selfupdate.VerifyAny(keys, body, sig); err != nil {
		return release{}, fmt.Errorf("%s.sig: %w, so the checksums are not the release's", path, err)
	}
	return parseRelease(version, body, repo)
}

// parseRelease reads a checksums.txt as cmd/release writes it, a SHA-256 and a
// file name to a line, and fails unless it gives one to every archive the
// install scripts download and every file the download section offers. repo
// is the source repository, whose GitHub release the files are offered from.
func parseRelease(version string, sums []byte, repo string) (release, error) {
	if !releaseVersion.MatchString(version) {
		return release{}, fmt.Errorf("-release %q is not a release's tag, such as v1.2.3", version)
	}
	rel := release{Version: version, Sums: map[string]string{}, Base: strings.TrimRight(repo, "/") + "/releases/download/" + version}
	for _, line := range strings.Split(string(siteout.LF(sums)), "\n") {
		if f := strings.Fields(line); len(f) == 2 && sha256Hex.MatchString(f[0]) {
			rel.Sums[f[1]] = f[0]
		}
	}
	for _, name := range archives(version) {
		if rel.Sums[name] == "" {
			return release{}, fmt.Errorf("the checksums give no SHA-256 for %s: are they %s's?", name, version)
		}
	}
	for _, s := range ideSystems {
		files := make([]ideFile, len(s.Files))
		for i, f := range s.Files {
			f.Name = "flockdeck_" + version + "_" + f.Suffix
			if f.Sum = rel.Sums[f.Name]; f.Sum == "" {
				return release{}, fmt.Errorf("the checksums give no SHA-256 for %s: are they %s's?", f.Name, version)
			}
			f.Served, f.URL = rel.served(f)
			files[i] = f
		}
		s.Files = files
		rel.Systems = append(rel.Systems, s)
	}
	return rel, nil
}

// bake writes rel into an install script: its version in place of @RELEASE@,
// and in place of @RELEASE_SUMS@ the lines of checksums.txt for its archives
// that end in suffix, the ones that script can download. Each has to be found
// exactly once, so a script that stops naming them fails here rather than
// going out with nothing to check against.
func bake(name string, script []byte, rel release, suffix string) ([]byte, error) {
	var sums strings.Builder
	sums.WriteString("\n")
	for _, a := range archives(rel.Version) {
		if strings.HasSuffix(a, suffix) {
			fmt.Fprintf(&sums, "%s  %s\n", rel.Sums[a], a)
		}
	}
	for _, r := range []struct{ from, to string }{{"@RELEASE@", rel.Version}, {"@RELEASE_SUMS@", sums.String()}} {
		if n := bytes.Count(script, []byte(r.from)); n != 1 {
			return nil, fmt.Errorf("%s says %s %d times, not once", name, r.from, n)
		}
		script = bytes.Replace(script, []byte(r.from), []byte(r.to), 1)
	}
	return script, nil
}

// served is the name the download section links f by, and its address.
// scripts/publish-downloads.sh puts a release's files under /latest/ with the
// version taken out of their names, so a release's are linked there. A
// pre-release moves nothing under /latest/, so its files are linked under its
// own version, by their full names.
func (r release) served(f ideFile) (name, url string) {
	if r.Prerelease() {
		return f.Name, downloadsURL + "/" + r.Version + "/" + f.Name
	}
	name = "flockdeck_" + f.Suffix
	return name, downloadsURL + "/latest/" + name
}

// The site's install section links the release's files on dl.flockdeck.ai,
// and shows each file's SHA-256 from its signed checksums.txt.

// ideFile is one file of an IDE release the page offers.
type ideFile struct {
	// Suffix is the file's name after "flockdeck_<version>_", as
	// ide/build/pack and the release workflow name it.
	Suffix string
	Label  string
	// Name and Sum are filled in by parseRelease: the file's full name and its
	// SHA-256. So are Served and URL, the name the page links it by and the
	// address (see served).
	Name, Sum, Served, URL string
}

// ideSystem is the files offered for one operating system, and what to know
// before opening them.
type ideSystem struct {
	ID, Name string
	Files    []ideFile
}

// Downloads are the files the install section offers under the tab for tab,
// "windows" or "unix" (macOS and Linux), in the order ideSystems gives them.
func (r release) Downloads(tab string) []ideFile {
	var files []ideFile
	for _, s := range r.Systems {
		if (s.ID == "windows") == (tab == "windows") {
			files = append(files, s.Files...)
		}
	}
	return files
}

// ideSystems are the files the install section offers, by system. The macOS
// tar.gz files are what the updater takes; the zip files are the ones made to
// download by hand (see ide/build/pack), so the page offers those.
var ideSystems = []ideSystem{
	{ID: "windows", Name: "Windows", Files: []ideFile{
		{Suffix: "windows-installer.exe", Label: "Windows installer (x64 and Arm)"},
		{Suffix: "windows_amd64.zip", Label: "Windows (x64)"},
		{Suffix: "windows_arm64.zip", Label: "Windows (Arm)"},
	}},
	{ID: "macos", Name: "macOS", Files: []ideFile{
		{Suffix: "darwin_arm64.zip", Label: "macOS (Apple silicon)"},
		{Suffix: "darwin_amd64.zip", Label: "macOS (Intel)"},
	}},
	{ID: "linux", Name: "Linux", Files: []ideFile{
		{Suffix: "linux_amd64.tar.gz", Label: "Linux (x64)"},
		{Suffix: "linux_arm64.tar.gz", Label: "Linux (Arm)"},
		{Suffix: "linux_amd64.deb", Label: "Linux .deb (x64)"},
		{Suffix: "linux_arm64.deb", Label: "Linux .deb (Arm)"},
		{Suffix: "linux_amd64.rpm", Label: "Linux .rpm (x64)"},
		{Suffix: "linux_arm64.rpm", Label: "Linux .rpm (Arm)"},
	}},
}
