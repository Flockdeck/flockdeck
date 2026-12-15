package vcs

import (
	"context"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// WorktreeDiff lists the tracked files under the checkout that differ between
// ref, a branch, tag or commit, and the working tree. Untracked files are not
// in it: git compares only what it tracks.
func WorktreeDiff(ctx context.Context, dir, ref string) (proto.WorktreeDiff, error) {
	var res proto.WorktreeDiff
	if err := refArg(ref); err != nil {
		return res, err
	}
	if _, err := repo(ctx, dir); err != nil {
		return res, err
	}
	// Comparing with the working tree runs whatever clean filter the
	// repository's own configuration names.
	if err := gitx.UnsafeReadConfig(ctx, dir); err != nil {
		return res, gitFailed(err)
	}
	id, err := resolveCommit(ctx, dir, ref)
	if err != nil {
		return res, err
	}
	res.Commit = id
	res.Files, res.Truncated, err = changedBetween(ctx, dir, id)
	return res, err
}

// CommitsDiff lists the files that differ between the commits from and ref
// name, from's side first. It reads no working tree.
func CommitsDiff(ctx context.Context, dir, from, ref string) (proto.WorktreeDiff, error) {
	var res proto.WorktreeDiff
	for _, r := range []string{from, ref} {
		if err := refArg(r); err != nil {
			return res, err
		}
	}
	if _, err := repo(ctx, dir); err != nil {
		return res, err
	}
	var err error
	if res.From, err = resolveCommit(ctx, dir, from); err != nil {
		return res, err
	}
	if res.Commit, err = resolveCommit(ctx, dir, ref); err != nil {
		return res, err
	}
	res.Files, res.Truncated, err = changedBetween(ctx, dir, res.From, res.Commit)
	return res, err
}

// refArg refuses a ref that cannot be one: empty, too long, or with a control
// character. It is always passed after --end-of-options too.
func refArg(ref string) error {
	if ref == "" || len(ref) > proto.MaxRefName {
		return coded(proto.CodeInvalid, "not a branch, tag or commit")
	}
	for _, r := range ref {
		if r < ' ' || r == 0x7f {
			return coded(proto.CodeInvalid, "not a branch, tag or commit")
		}
	}
	return nil
}
