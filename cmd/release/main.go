// Command release makes the release signing key, writes checksums.txt for a
// directory of built archives, and signs them (sign.go) in the form the
// updater (internal/selfupdate) checks.
//
// It builds nothing. The old app's packaging was removed with the old app (tag
// old-app-final has it); the IDE's own packaging is a later task.
//
// Usage:
//
//	go run ./cmd/release -sums -out dist                 write checksums.txt
//	go run ./cmd/release -sign -version v1.4.0           sign it (sign.go)
//	go run ./cmd/release -keygen flockdeck-release.key   make the signing key
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// platforms is every platform a release ships for: a release that lacks one is
// not signed.
var platforms = []struct{ OS, Arch string }{
	{"windows", "amd64"},
	{"windows", "arm64"},
	{"linux", "amd64"},
	{"linux", "arm64"},
	{"darwin", "amd64"},
	{"darwin", "arm64"},
}

const binary = "flockdeck"

// archiveExt is the kind of archive each platform ships as.
func archiveExt(goos string) string {
	if goos == "windows" {
		return ".zip"
	}
	return ".tar.gz"
}

func main() {
	var (
		version = flag.String("version", "dev", "version of the release being signed")
		out     = flag.String("out", "dist", "directory holding the archives")
		keygen  = flag.String("keygen", "", "write a new release signing key to this `file`, print its public key, and stop")
		standby = flag.Bool("standby", false, "with -keygen, make the standby key instead of the primary: for releaseKeyStandby, kept offline, never in a repository secret")
		sign    = flag.Bool("sign", false, "sign the release already built in -out with the key in "+signingKeyEnv+", and write its manifest and latest.json")
		base    = flag.String("base", selfupdate.Site, "where the download site serves releases, for the URLs in the manifest")
		notes   = flag.String("notes", "", "a `file` of release notes to put in the manifest")
		testKey = flag.Bool("test-key", false, "with -sign, accept a key the updater does not trust, to try the upload against a store of your own; never for a release")
		sums    = flag.Bool("sums", false, "write checksums.txt for the archives in -out")
	)
	flag.Parse()

	var err error
	switch {
	case *keygen != "":
		err = runKeygen(*keygen, *standby, os.Stdout, os.Stderr)
	case *sign:
		err = runSign(signing{
			version: *version, out: *out, base: *base, notes: *notes,
			key: os.Getenv(signingKeyEnv), anyKey: *testKey, now: time.Now(),
		})
	case *sums:
		err = runSums(*out)
	default:
		err = errors.New("say what to do: -keygen, -sums or -sign")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

// runSums writes checksums.txt for the archives already sitting in out,
// rather than building anything -- for a release assembled from more than one
// machine's -platforms build, once every archive has been gathered into one
// directory.
func runSums(out string) error {
	entries, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	skip := map[string]bool{"checksums.txt": true, "checksums.txt.sig": true, "manifest.json": true, "manifest.json.sig": true, "latest.json": true}
	sums := map[string]string{}
	for _, e := range entries {
		if e.IsDir() || skip[e.Name()] {
			continue
		}
		sum, err := sha256File(filepath.Join(out, e.Name()))
		if err != nil {
			return err
		}
		sums[e.Name()] = sum
	}
	return writeSums(filepath.Join(out, "checksums.txt"), sums)
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// writeSums writes the file the updater reads to check what it downloaded, in
// the format sha256sum produces, so the same file also works for anyone
// checking a download by hand.
func writeSums(path string, sums map[string]string) error {
	names := make([]string, 0, len(sums))
	for n := range sums {
		names = append(names, n)
	}
	sort.Strings(names)

	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "%s  %s\n", sums[n], n)
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
