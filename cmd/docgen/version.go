package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Every page says which Flockdeck release it was last updated with. The docs
// repository records the release its pages were generated from in a stamp
// file, "<tag> <commit>", which its tools/docdrift/generated.sh writes and
// checks; docgen reads the tag from there unless it is told one.

// stampFile is the docs repository's record of the release its pages came
// from, at its root.
const stampFile = ".docs-generated-from"

// releaseTag is a Flockdeck release's tag: v1.0.12, or v1.1.0-rc.1.
var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

// stampedVersion is the release tag in the stamp file at the root of out.
func stampedVersion(out string) (string, error) {
	b, err := os.ReadFile(filepath.Join(out, stampFile))
	if err != nil {
		return "", fmt.Errorf("say which release the pages are for with -version, or in %s: %w", stampFile, err)
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return "", fmt.Errorf("%s is empty; it should read \"<tag> <commit>\"", stampFile)
	}
	return fields[0], nil
}
