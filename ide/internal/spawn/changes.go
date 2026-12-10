package spawn

// What a helper changed in its checkout, read when it finishes.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/gitx"
)

// Checkout reads a checkout: what is checked out and what changed. Git is the
// one the host uses.
type Checkout interface {
	// Head is the commit checked out in dir, or "" when there is none.
	Head(ctx context.Context, dir string) string
	// Changes is the branch, and the commits and files changed since base.
	// Untracked files count as changed.
	Changes(dir, base string) (branch string, commits, files []string)
	// Hash is a hash of a file in dir named as Changes names it, or "" when it
	// cannot be read.
	Hash(dir, name string) string
	// Made is the ids of the commits since base, at most 200.
	Made(dir, base string) []string
}

// Git reads checkouts with git.
type Git struct{}

// Head runs git rev-parse HEAD.
func (Git) Head(ctx context.Context, dir string) string {
	out, _ := gitx.ReadOnly(ctx, dir, "rev-parse", "HEAD")
	return strings.TrimSpace(out)
}

// Changes asks git what a helper did since base, at most 200 of each.
func (Git) Changes(dir, base string) (branch string, commits, files []string) {
	commits, files = []string{}, []string{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// split reads git's output in parts ending in sep. Paths are read with -z,
	// so that a name is as it is on disk and not quoted.
	split := func(sep string, trim bool, args ...string) []string {
		out, err := gitx.ReadOnly(ctx, dir, args...)
		if err != nil {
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
		commits = append(commits, split("\n", true, "log", "--format=%h %s", base+"..HEAD", "--")...)
		// --no-renames: a moved or replaced file is listed under the name it
		// left as well, so a deletion is not hidden from the reviewer.
		files = append(files, split("\x00", false, "diff", "--name-only", "--no-renames", "-z", base, "--")...)
	}
	files = append(files, split("\x00", false, "ls-files", "--others", "--exclude-standard", "-z")...)
	return branch, commits, files
}

// dirtyAt is what is already changed in dir since base, with a hash of each
// file's content, so that a helper sharing the folder is not given it.
func (t *Team) dirtyAt(dir, base string) map[string]string {
	_, _, files := t.checkout.Changes(dir, base)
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
func (Git) Made(dir, base string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := gitx.ReadOnly(ctx, dir, "rev-list", "--max-count=200", base+"..HEAD", "--")
	if err != nil {
		return nil
	}
	return strings.Fields(out)
}

// Hash is a SHA-256 of the file's content.
func (Git) Hash(dir, name string) string {
	f, err := os.Open(filepath.Join(dir, filepath.FromSlash(name)))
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
