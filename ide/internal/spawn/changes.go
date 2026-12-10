package spawn

// What a helper changed in its checkout, read from git when it finishes.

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

// changes is what git says a helper did since base.
func changes(dir, base string) (branch string, commits, files []string) {
	commits, files = []string{}, []string{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	lines := func(args ...string) []string {
		out, err := gitx.ReadOnly(ctx, dir, args...)
		if err != nil {
			return nil
		}
		var l []string
		for _, s := range strings.Split(out, "\n") {
			if s = strings.TrimSpace(s); s != "" && len(l) < 200 {
				l = append(l, s)
			}
		}
		return l
	}
	if l := lines("rev-parse", "--abbrev-ref", "HEAD"); len(l) > 0 {
		branch = l[0]
	}
	if base != "" {
		commits = append(commits, lines("log", "--format=%h %s", base+"..HEAD", "--")...)
		files = append(files, lines("diff", "--name-only", base, "--")...)
	}
	files = append(files, lines("ls-files", "--others", "--exclude-standard")...)
	return branch, commits, files
}

// dirtyAt is what is already changed in dir since base, with a hash of each
// file's content, so that a helper sharing the folder is not given it.
func dirtyAt(dir, base string) map[string]string {
	_, _, files := changes(dir, base)
	if len(files) == 0 {
		return nil
	}
	dirty := make(map[string]string, len(files))
	for _, name := range files {
		dirty[name] = contentHash(dir, name)
	}
	return dirty
}

// contentHash is a hash of a file in dir named as git names it, or empty when
// it cannot be read.
func contentHash(dir, name string) string {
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
