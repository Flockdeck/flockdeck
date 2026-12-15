package files

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Find writes the files of the checkout at dir whose path has the letters of
// query in order, whatever their case, one JSON string per line: the files git
// tracks first, then those it neither tracks nor ignores. Each keystroke in
// the command box asks again, so the tracked files are listed again only when
// git's index changed, and the others at most every untrackedFresh. Hidden files and what a skip reports are left out.
// Cancelling ctx stops it.
//
// files.names sends every name in one message, and stopped at 900 KB: in a
// repository of 100,000 files the command box knew 26,775 of them, after six
// seconds, most of them git looking for untracked files.
func Find(ctx context.Context, dir, query string, w io.Writer, skip ...func(rel string) bool) error {
	if err := refuse(dir, "."); err != nil {
		return err
	}
	want := strings.ToLower(shown(query))
	hidden := newShield(dir)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	send := func(paths []string) error {
		for _, p := range paths {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !inOrder(want, strings.ToLower(shown(p))) || hidden.hides(p) || skipped(skip, p) {
				continue
			}
			if err := enc.Encode(shown(p)); err != nil {
				return err
			}
		}
		return nil
	}
	if !gitx.IsRepo(dir) {
		all, _, err := listFiles(ctx, dir, maxSearched)
		if err != nil {
			return fsError(err)
		}
		return send(all)
	}
	tracked, relisted, err := lists.get("tracked\x00"+dir, func() ([]string, func() bool, error) { return listTracked(ctx, dir) })
	if err != nil {
		return err
	}
	if relisted {
		// A file git did not track may be tracked now.
		lists.drop("untracked\x00" + dir)
	}
	if err := send(tracked); err != nil {
		return err
	}
	untracked, _, err := lists.get("untracked\x00"+dir, func() ([]string, func() bool, error) {
		paths, err := lsUntracked(ctx, dir)
		at := time.Now()
		return paths, func() bool { return time.Since(at) < untrackedFresh }, err
	})
	if err != nil {
		return err
	}
	return send(untracked)
}

// inOrder reports whether the letters of q are in t in order, as the command
// box matches; both are lower case already.
func inOrder(q, t string) bool {
	for _, r := range q {
		i := strings.IndexRune(t, r)
		if i < 0 {
			return false
		}
		t = t[i+len(string(r)):]
	}
	return true
}

// untrackedFresh is how long a list of the files git does not track is used
// again. Listing them took 5 seconds in a repository of 100,000 files, and
// each key typed asks; a file made in that time is found at the next ask
// after it.
const untrackedFresh = 10 * time.Second

// listTracked is the files git tracks in dir, sorted, and whether they are
// still those: git's index has the size and time it had before they were
// listed, so a change while git listed is seen at the next ask.
func listTracked(ctx context.Context, dir string) ([]string, func() bool, error) {
	at, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return nil, nil, api.Errorf(proto.CodeGit, "git could not list the files")
	}
	index := strings.TrimSpace(at)
	before, statErr := os.Stat(index)
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLsFiles, "ls-files", "-z", "--cached")
	if err != nil {
		return nil, nil, api.Errorf(proto.CodeGit, "git could not list the files")
	}
	paths := strings.Split(out, "\x00")
	same := func() bool {
		now, err := os.Stat(index)
		return statErr == nil && err == nil && now.Size() == before.Size() && now.ModTime().Equal(before.ModTime())
	}
	return sortedUnique(paths[:len(paths)-1]), same, nil
}

// lists keeps the last few lists of files Find made, each until it says it is
// stale.
var lists = &listCache{kept: map[string]*listing{}}

// maxLists is how many lists are kept: the tracked and untracked files of
// four checkouts.
const maxLists = 8

type listCache struct {
	mu   sync.Mutex
	kept map[string]*listing
}

type listing struct {
	paths []string
	valid func() bool
	used  time.Time
}

// get is the list kept under key while it is valid, or the one list makes,
// and which it is.
func (c *listCache) get(key string, list func() ([]string, func() bool, error)) (paths []string, listed bool, err error) {
	c.mu.Lock()
	l := c.kept[key]
	c.mu.Unlock()
	if l == nil || !l.valid() {
		paths, valid, err := list()
		if err != nil {
			return nil, false, err
		}
		l, listed = &listing{paths: paths, valid: valid}, true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	l.used = time.Now()
	c.kept[key] = l
	for len(c.kept) > maxLists {
		oldest := ""
		for k, x := range c.kept {
			if oldest == "" || x.used.Before(c.kept[oldest].used) {
				oldest = k
			}
		}
		delete(c.kept, oldest)
	}
	return l.paths, listed, nil
}

func (c *listCache) drop(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.kept, key)
}
