// Package update finds, verifies and stages the IDE's releases, and runs the
// restart that puts one in place.
//
// The IDE's releases are the GitHub releases of this repository tagged ide-v*.
// "Latest" is never asked for: it names the old app's releases (7.7).
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// TagPrefix starts the tag of every release of the IDE.
const TagPrefix = "ide-"

const githubAPI = "https://api.github.com"

// version returns the vX.Y.Z of an IDE tag, if it is one.
func version(tag string) (string, bool) {
	v, ok := strings.CutPrefix(tag, TagPrefix)
	if !ok || !strings.HasPrefix(v, "v") || !selfupdate.Parseable(v) {
		return "", false
	}
	return v, true
}

// Newer reports whether tag is a later release than the running version. A
// build that is not of a release is newer than nothing and older than nothing.
func Newer(tag, current string) bool {
	a, ok := version(tag)
	b, ok2 := version(current)
	return ok && ok2 && selfupdate.Newer(a, b)
}

// releases returns the published releases of the IDE, newest first, without
// drafts and candidates.
func releases(ctx context.Context, api string) ([]*selfupdate.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/repos/"+selfupdate.Repo+"/releases?per_page=100", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "flockdeck-updater")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("the release list could not be reached")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the release list answered %d", resp.StatusCode)
	}
	var all []*selfupdate.Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&all); err != nil {
		return nil, errors.New("the release list could not be read")
	}
	out := slices.DeleteFunc(all, func(r *selfupdate.Release) bool {
		v, ok := version(r.Version)
		// Not r.Pre: every release of the IDE is marked a pre-release, so that
		// installed copies of the old app pass over it. A candidate says so in
		// its tag.
		return !ok || r.Draft || strings.Contains(v, "-")
	})
	slices.SortStableFunc(out, func(a, b *selfupdate.Release) int {
		switch {
		case Newer(a.Version, b.Version):
			return -1
		case Newer(b.Version, a.Version):
			return 1
		}
		return 0
	})
	return out, nil
}
