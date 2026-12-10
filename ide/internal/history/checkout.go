package history

import (
	"context"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Checkouts is the Source of files on disk, read with the same checks as the
// editor's reads and writes.
type Checkouts struct{}

var _ Source = Checkouts{}

// Read returns a file, refusing one larger than MaxSize without reading it.
func (Checkouts) Read(dir, rel string) ([]byte, error) {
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
// repository ignores nothing.
func (Checkouts) Ignored(dir string, rels []string) map[string]bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	args := []string{"ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--"}
	for _, r := range rels {
		args = append(args, ":(literal)"+r)
	}
	out, err := gitx.ReadOnly(ctx, dir, args...)
	if err != nil {
		return nil
	}
	ignored := map[string]bool{}
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" {
			ignored[p] = true
		}
	}
	return ignored
}

// Write saves a file as the editor does.
func (Checkouts) Write(dir, rel, expected string, data []byte) error {
	return files.Write(dir, rel, expected, data)
}

// Version is the editor's version of contents.
func (Checkouts) Version(data []byte) string { return files.Version(data) }
