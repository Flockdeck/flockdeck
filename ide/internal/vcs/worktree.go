package vcs

import (
	"context"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// NewWorktree makes a worktree beside the repository at dir on a new branch
// from its HEAD, and returns the worktree's folder.
func NewWorktree(ctx context.Context, dir, branch string) (string, error) {
	// Refuses a folder that is not in a working tree.
	if _, err := repo(ctx, dir); err != nil {
		return "", err
	}
	// check-ref-format refuses what git cannot hold; a leading dash would be
	// read as a flag, and "@" alone as HEAD, which check-ref-format allows
	// under refs/heads/.
	if branch == "" || branch == "@" || branch[0] == '-' {
		return "", coded(proto.CodeInvalid, "that is not a branch name")
	}
	if _, err := gitx.ReadOnly(ctx, dir, "check-ref-format", "refs/heads/"+branch); err != nil {
		return "", coded(proto.CodeInvalid, "that is not a branch name")
	}
	root, err := gitx.Root(dir)
	if err != nil {
		return "", gitFailed(err)
	}
	if gitx.BranchExists(root, branch) {
		return "", coded(proto.CodeInvalid, "a branch with this name already exists")
	}
	path := gitx.DefaultWorktreePath(root, branch)
	if err := gitx.AddNewBranch(root, path, branch); err != nil {
		return "", gitFailed(err)
	}
	return path, nil
}
