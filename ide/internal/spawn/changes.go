package spawn

// What a helper changed in its checkout, read when it finishes.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/internal/diskfile"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Checkout reads a checkout: what is checked out and what changed. Git is the
// one the host uses.
type Checkout interface {
	// Head is the commit checked out in dir, or "" when there is none. An error
	// is git giving no answer (see gitx.Unanswered): what is checked out is
	// then unknown, not nothing.
	Head(ctx context.Context, dir string) (string, error)
	// Changes is the branch, and the commits and files changed since base.
	// Untracked files count as changed. An error says git could not be
	// asked all of it, and what it did answer is returned with it.
	Changes(ctx context.Context, dir, base string) (branch string, commits, files []string, err error)
	// Hash is a hash of a file in dir named as Changes names it, or "" when it
	// cannot be read.
	Hash(dir, name string) string
	// Made is the ids of the commits since base, at most 200. An error says
	// git could not be asked.
	Made(ctx context.Context, dir, base string) ([]string, error)
}

// Git reads checkouts with git.
type Git struct{}

// Head runs git rev-parse HEAD.
func (Git) Head(ctx context.Context, dir string) (string, error) {
	out, err := gitx.ReadOnly(ctx, dir, "rev-parse", "HEAD")
	if gitx.Unanswered(err) {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Changes asks git what a helper did since base, at most 200 of each.
//
// Each run of git has gitx's own bound. There was one of three seconds for
// all of them as well, and on a busy machine it ran out part way: the
// helper was then reported to have changed nothing, and a folder's own
// changes were taken for none when a helper started there.
func (Git) Changes(ctx context.Context, dir, base string) (branch string, commits, files []string, err error) {
	commits, files = []string{}, []string{}
	// split reads git's output in parts ending in sep. Paths are read with -z,
	// so that a name is as it is on disk and not quoted. A listing over
	// maxListing is left out, and is not a failure.
	split := func(sep string, trim bool, args ...string) []string {
		out, rerr := gitx.ReadOnlyCapped(ctx, dir, maxListing, args...)
		if rerr != nil {
			if !errors.Is(rerr, gitx.ErrTooLarge) && err == nil {
				err = rerr
			}
			return nil
		}
		var l []string
		for _, s := range strings.Split(out, sep) {
			if trim {
				s = strings.TrimSpace(s)
			}
			if s != "" && len(l) < 200 {
				l = append(l, s)
			}
		}
		return l
	}
	if l := split("\n", true, "rev-parse", "--abbrev-ref", "HEAD"); len(l) > 0 {
		branch = l[0]
	}
	if base != "" {
		commits = append(commits, split("\n", true, "log", "--no-show-signature", "--format=%h %s", base+"..HEAD", "--")...)
		// diff-index compares base with the working tree without writing the
		// index, which git diff rewrites on finding stale stat data, taking
		// index.lock under the helper's own git commands. Comparing the working
		// tree runs the clean filter the repository's own configuration names:
		// while it names one, only the commits are compared.
		against := []string{"diff-index", base}
		if gitx.UnsafeReadConfig(ctx, dir) != nil {
			against = []string{"diff", base, "HEAD"} // reads no working tree: two commits
		}
		// --numstat compares content, where --name-only also lists a file whose
		// stat data alone is stale. --no-renames: a moved or replaced file is
		// listed under the name it left as well, so a deletion is not hidden
		// from the reviewer.
		diff := slices.Concat([]string{"-c", "diff.relative=false", against[0], "--numstat", "--no-renames",
			"--no-ext-diff", "--no-textconv", "-z"}, against[1:], []string{"--"})
		for _, line := range split("\x00", false, diff...) {
			if path, ok := numstatPath(line); ok {
				files = append(files, path)
			}
		}
	}
	files = append(files, split("\x00", false, "ls-files", "--others", "--exclude-standard", "-z")...)
	return branch, commits, files, err
}

// dirtyAt is what is already changed in dir since base, with a hash of each
// file's content, so that a helper sharing the folder is not given it.
func (t *Team) dirtyAt(ctx context.Context, dir, base string) map[string]string {
	_, _, files, err := t.checkout.Changes(ctx, dir, base)
	if err != nil {
		t.log.Printf("spawn: what %s had changed before the helper could not all be read: %v", dir, err)
	}
	if len(files) == 0 {
		return nil
	}
	dirty := make(map[string]string, len(files))
	for _, name := range files {
		dirty[name] = t.checkout.Hash(dir, name)
	}
	return dirty
}

// Made runs git rev-list base..HEAD.
func (Git) Made(ctx context.Context, dir, base string) ([]string, error) {
	out, err := gitx.ReadOnly(ctx, dir, "rev-list", "--max-count=200", base+"..HEAD", "--")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// maxListing is the most a listing of commits or files may be. Past it the
// list is left out rather than held.
const maxListing = 4 << 20

// Hash is a SHA-256 of the file's content, or of a link's target as git keeps
// it. Anything else, such as a pipe or a device, is "": reading it might never
// end.
func (Git) Hash(dir, name string) string {
	path := filepath.Join(dir, filepath.FromSlash(name))
	fi, err := os.Lstat(path)
	if err != nil {
		return ""
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return ""
		}
		sum := sha256.Sum256([]byte(target))
		return hex.EncodeToString(sum[:])
	}
	if !diskfile.Regular(fi, path) {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// numstatPath is the path of one entry of git's --numstat -z without renames:
// lines added, lines removed, then the path, separated by tabs.
func numstatPath(entry string) (string, bool) {
	parts := strings.SplitN(entry, "\t", 3)
	return parts[len(parts)-1], len(parts) == 3 && parts[2] != ""
}
