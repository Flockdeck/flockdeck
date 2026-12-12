package vcs

// Two branches side by side: the commits each has that the other does not.

import (
	"context"
	"errors"
	"strconv"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// CompareBranches lists the commits in a that b does not have, and those in
// b that a does not have, newest first and at most MaxCompareCommits of each.
func CompareBranches(ctx context.Context, dir, a, b string) (proto.CompareBranchesResult, error) {
	res := proto.CompareBranchesResult{OnlyA: []proto.CommitInfo{}, OnlyB: []proto.CommitInfo{}}
	for _, ref := range []string{a, b} {
		if err := checkRev(ref); err != nil {
			return res, err
		}
		if _, err := resolveCommit(ctx, dir, ref); err != nil {
			return res, err
		}
	}
	prefix, err := repo(ctx, dir)
	if err != nil {
		return res, err
	}
	if res.OnlyA, res.MoreA, err = commitsBetween(ctx, dir, prefix, b, a); err != nil {
		return res, err
	}
	res.OnlyB, res.MoreB, err = commitsBetween(ctx, dir, prefix, a, b)
	return res, err
}

// commitsBetween is the commits in to that from does not have, and whether
// there are more than MaxCompareCommits. In a folder of a repository, only
// the commits that changed it count, as in the log.
func commitsBetween(ctx context.Context, dir, prefix, from, to string) ([]proto.CommitInfo, bool, error) {
	layout := newCommitLayout()
	args := append(append([]string(nil), logArgs...), layout.format(false), "-n", strconv.Itoa(proto.MaxCompareCommits+1), from+".."+to, "--")
	if prefix != "" {
		args = append(args, ".")
	}
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, args...)
	if errors.Is(err, gitx.ErrTooLarge) {
		return nil, false, coded(proto.CodeTooLarge, "the commits between these branches are too many to list")
	}
	if err != nil {
		return nil, false, gitFailed(err)
	}
	commits, _ := layout.parse(out, false)
	if len(commits) > proto.MaxCompareCommits {
		return commits[:proto.MaxCompareCommits], true, nil
	}
	return commits, false, nil
}
