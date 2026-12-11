package vcs

import (
	"context"
	"strings"

	"github.com/jmwri/flockdeck/internal/gitx"
)

// TrackedUnder lists the files git tracks under path in dir, relative to dir
// and with forward slashes. A folder that is not in a repository tracks
// nothing. Listing the index runs no program the repository configures.
func TrackedUnder(ctx context.Context, dir, path string) ([]string, error) {
	if !gitx.IsRepo(dir) {
		return nil, nil
	}
	out, err := gitx.ReadOnly(ctx, dir, "ls-files", "-z", "--", literal(path))
	if err != nil {
		return nil, gitFailed(err)
	}
	var list []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			list = append(list, f)
		}
	}
	return list, nil
}
