package vcs

// A branch's summary: what a checkout's branch holds that the project's own
// checkout does not. It reads only, so a Watch device may ask for it.

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// BranchSummary is the newest limit commits of from's branch that into's does
// not have, and the files the branch changed since it left into's.
func BranchSummary(ctx context.Context, from, into string, limit int) (proto.BranchSummary, error) {
	s := proto.BranchSummary{Commits: []proto.CommitInfo{}, Files: []proto.FileStat{}}
	source, err := at(ctx, from)
	if err != nil {
		return s, err
	}
	s.Branch, s.Commit = source.branch, source.commit
	target, err := at(ctx, into)
	if err != nil {
		return s, err
	}
	s.Into, s.IntoCommit = target.branch, target.commit
	only := s.IntoCommit + ".." + s.Commit
	count, err := line(ctx, from, "rev-list", "--count", only, "--")
	if err != nil {
		return s, err
	}
	if s.Total, _ = strconv.Atoi(count); s.Total == 0 {
		return s, nil
	}
	layout := newCommitLayout()
	out, err := gitx.ReadOnlyCapped(ctx, from, maxLogRead, append(append([]string(nil), logArgs...), layout.format(false), "-n", strconv.Itoa(limit), only, "--")...)
	if err != nil {
		return s, readFailed(err)
	}
	s.Commits, _ = layout.parse(out, false)
	// The three dots diff from where the branch left into's, as a merge would.
	out, err = gitx.ReadOnlyCapped(ctx, from, maxLogRead, branchStat(s.IntoCommit+"..."+s.Commit, "-z")...)
	if err != nil {
		return s, readFailed(err)
	}
	s.Files, s.FilesCut = fileStats(out, proto.MaxSummaryFiles)
	return s, nil
}

func readFailed(err error) error {
	if errors.Is(err, gitx.ErrTooLarge) {
		return coded(proto.CodeTooLarge, "this branch's summary is too large to read")
	}
	return gitFailed(err)
}

// fileStats reads `git diff --numstat -z --no-renames`: "added\tremoved\tpath"
// records ending in NUL, with "-" for both counts of a binary file.
func fileStats(out string, most int) (files []proto.FileStat, cut bool) {
	files = []proto.FileStat{}
	for _, rec := range strings.Split(out, "\x00") {
		added, rest, ok := strings.Cut(rec, "\t")
		removed, path, ok2 := strings.Cut(rest, "\t")
		if !ok || !ok2 || path == "" {
			continue
		}
		if len(files) == most {
			return files, true
		}
		a, errA := strconv.Atoi(added)
		r, errR := strconv.Atoi(removed)
		files = append(files, proto.FileStat{Path: path, Added: a, Removed: r, Binary: errA != nil || errR != nil})
	}
	return files, false
}
