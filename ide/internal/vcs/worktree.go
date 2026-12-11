package vcs

import (
	"context"

	"github.com/jmwri/flockdeck/internal/gitx"
)

// NewWorktree makes a worktree beside the repository at dir on a new branch
// from its HEAD, and returns the worktree's folder.
func NewWorktree(ctx context.Context, dir, branch string) (string, error) {
	// Refuses a folder that is not in a working tree.
	if _, err := repo(ctx, dir); err != nil {
		return "", err
	}
	if err := newBranchName(ctx, dir, branch); err != nil {
		return "", err
	}
	root, err := gitx.Root(dir)
	if err != nil {
		return "", gitFailed(err)
	}
	path := gitx.DefaultWorktreePath(root, branch)
	if err := gitx.AddNewBranch(root, path, branch); err != nil {
		return "", gitFailed(err)
	}
	return path, nil
}
