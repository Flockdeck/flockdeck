// Package update finds, verifies and stages the IDE's releases, and runs the
// restart that puts one in place.
//
// The IDE's releases are tagged vX.Y.Z from v1.0.0 on, and ide-vX.Y.Z before
// that. The old app's tags are v0.x, so a plain tag below v1.0.0 is not the
// IDE's. As in the old app, the download site says which release is the latest
// and serves it. GitHub holds the list of earlier versions and answers when the
// site cannot. GitHub's "latest" is never asked for: the list is read whole and
// ordered here.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// TagPrefix starts the tag of the IDE's releases before v1.0.0.
const TagPrefix = "ide-"

// firstPlainMajor is the first major version whose tags carry no prefix. The
// earlier Flockdeck's releases are below it, and are not to be offered to an
// IDE as an update.
const firstPlainMajor = 1

var plainMajor = regexp.MustCompile(`^v([0-9]+)\.`)

const githubAPI = "https://api.github.com"

// version returns the vX.Y.Z of an IDE tag, if it is one: ide-vX.Y.Z, or
// vX.Y.Z with X at least 1.
func version(tag string) (string, bool) {
	v, prefixed := strings.CutPrefix(tag, TagPrefix)
	if !strings.HasPrefix(v, "v") || !selfupdate.Parseable(v) {
		return "", false
	}
	if !prefixed {
		m := plainMajor.FindStringSubmatch(v)
		if m == nil {
			return "", false
		}
		if major, err := strconv.Atoi(m[1]); err != nil || major < firstPlainMajor {
			return "", false
		}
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

// siteTimeout bounds one read of the site, so that GitHub is still reached.
const siteTimeout = 30 * time.Second

// siteLatest is the release the download site names as the latest, its
// manifest's signature checked.
func siteLatest(ctx context.Context) (*selfupdate.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, siteTimeout)
	defer cancel()
	r, err := selfupdate.LatestFromSite(ctx)
	if err != nil {
		return nil, err
	}
	if _, ok := version(r.Version); !ok {
		return nil, fmt.Errorf("the download site names %s, which is not a release of this program", r.Version)
	}
	return r, nil
}

// siteRelease is the site's copy of one release.
func siteRelease(ctx context.Context, tag string) (*selfupdate.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, siteTimeout)
	defer cancel()
	return selfupdate.FromSite(ctx, tag)
}

// releases returns the published releases of the IDE on GitHub, newest first, without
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
	newestFirst(out)
	return out, nil
}

func newestFirst(list []*selfupdate.Release) {
	slices.SortStableFunc(list, func(a, b *selfupdate.Release) int {
		switch {
		case Newer(a.Version, b.Version):
			return -1
		case Newer(b.Version, a.Version):
			return 1
		}
		return 0
	})
}
