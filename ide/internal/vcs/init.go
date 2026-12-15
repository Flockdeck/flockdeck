package vcs

import (
	"context"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Init makes dir, a folder in no repository, a git repository of its own,
// with git's own choice of first branch. It writes no file and commits
// nothing: the files are then changes, for the first commit.
func Init(ctx context.Context, dir string) error {
	if gitx.IsRepoUntil(ctx, dir) {
		return coded(proto.CodeConflict, "this folder is already in a git repository")
	}
	if err := gitx.WriteIndex(dir, "", "init"); err != nil {
		return gitFailed(err)
	}
	return nil
}
