package history

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Checkouts is the Source of files on disk, read with the same checks as the
// editor's reads and writes.
type Checkouts struct{}

var _ Source = Checkouts{}

// Read returns a file, refusing one larger than MaxSize without reading it,
// and git's own files however they are reached.
func (Checkouts) Read(dir, rel string) ([]byte, error) {
	if files.InGit(dir, rel) {
		return nil, ErrNotKept
	}
	if n, err := files.Size(dir, rel); err != nil {
		return nil, err
	} else if n > MaxSize {
		return nil, ErrNotKept
	}
	data, _, err := files.Read(dir, rel)
	return data, err
}

// Exists says whether a regular file or a link to one is at rel.
func (Checkouts) Exists(dir, rel string) bool {
	_, err := files.Size(dir, rel)
	return err == nil
}

// Ignored asks git which of rels it ignores. A folder that is not a
// repository ignores nothing; in a repository git cannot answer for, every
// path counts as ignored, so nothing is kept that git would have hidden. The
// paths go in batches that keep each command line well under Windows' limit.
func (Checkouts) Ignored(dir string, rels []string) map[string]bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ignored := map[string]bool{}
	for len(rels) > 0 {
		args := []string{"ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--"}
		n := 0
		for _, r := range rels {
			if n > 0 && n+len(r) > argBytes {
				break
			}
			args = append(args, ":(literal)"+r)
			n += len(r) + 12
		}
		asked := len(args) - 6
		out, err := gitx.ReadOnly(ctx, dir, args...)
		if err != nil {
			if gitx.IsRepo(dir) {
				for _, r := range rels {
					ignored[r] = true
				}
			}
			return ignored
		}
		rels = rels[asked:]
		for p := range strings.SplitSeq(out, "\x00") {
			if p != "" {
				ignored[p] = true
			}
		}
	}
	return ignored
}

// argBytes is how much of a git command line one batch of paths takes.
const argBytes = 16 << 10

// Write saves a file as the editor does. A file that must not exist yet gets
// back the folders it was in, which may have been deleted with it.
func (Checkouts) Write(dir, rel, expected string, data []byte) error {
	if folder := path.Dir(rel); expected == "" && folder != "." {
		parts := strings.Split(folder, "/")
		for i := range parts {
			// One that is there already is refused, and left as it is.
			_ = files.Create(dir, strings.Join(parts[:i+1], "/"), proto.KindDir)
		}
	}
	return files.Write(dir, rel, expected, data)
}

// Version is the editor's version of contents.
func (Checkouts) Version(data []byte) string { return files.Version(data) }
