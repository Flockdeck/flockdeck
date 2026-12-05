package vcs

// Merging a checkout's branch into the project's own checkout. The caller names
// both commits it showed the user, and only those are merged.

import (
	"context"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

const maxMergeDiff = 256 << 10

func line(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitx.ReadOnly(ctx, dir, args...)
	if err != nil {
		return "", gitFailed(err)
	}
	return strings.TrimSpace(out), nil
}

// at is the branch and commit of a checkout; branch is empty when detached.
func at(ctx context.Context, dir string) (branch, commit string, err error) {
	if _, err := repo(ctx, dir); err != nil {
		return "", "", err
	}
	if commit, err = line(ctx, dir, "rev-parse", "--verify", "HEAD"); err != nil {
		return "", "", err
	}
	branch, _ = line(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	return branch, commit, nil
}

// MergePreview describes what merging from's branch into into's would take.
// Blocked is set when git alone says it cannot be done.
func MergePreview(ctx context.Context, from, into string) (proto.MergeState, error) {
	var s proto.MergeState
	var err error
	if s.Branch, s.Commit, err = at(ctx, from); err != nil {
		return s, err
	}
	if s.Into, s.IntoCommit, err = at(ctx, into); err != nil {
		return s, err
	}
	count, err := line(ctx, from, "rev-list", "--count", s.IntoCommit+".."+s.Commit, "--")
	if err != nil {
		return s, err
	}
	s.Commits, _ = strconv.Atoi(count)
	switch {
	case s.Branch == "" || s.Into == "":
		s.Blocked = "A detached HEAD cannot be merged."
	case s.Branch == s.Into:
		s.Blocked = "This is the project's own checkout."
	case s.Commits == 0:
		s.Blocked = "There is nothing to merge."
	}
	if s.Subject, err = line(ctx, from, "log", "-1", "--format=%s", s.Commit, "--"); err != nil {
		return s, err
	}
	span := s.IntoCommit + "..." + s.Commit
	numbers, err := line(ctx, from, "diff", "--numstat", "--no-renames", span, "--")
	if err != nil {
		return s, err
	}
	for _, l := range strings.Split(numbers, "\n") {
		if f := strings.Fields(l); len(f) >= 3 {
			s.Files++
			// A binary file has "-" for both.
			a, _ := strconv.Atoi(f[0])
			r, _ := strconv.Atoi(f[1])
			s.Added, s.Removed = s.Added+a, s.Removed+r
		}
	}
	diff, err := gitx.ReadOnlyCapped(ctx, from, maxMergeDiff, "diff", "--no-color", "--no-ext-diff", "--no-textconv", span, "--")
	if err != nil {
		s.DiffCut = true
	} else {
		s.Diff = string(diff)
	}
	if s.Blocked == "" {
		changed, err := line(ctx, into, "status", "--porcelain", "--untracked-files=no")
		if err != nil {
			return s, err
		}
		if changed != "" {
			s.Blocked = s.Into + " has uncommitted changes."
		}
	}
	return s, nil
}

// Merge merges commit into into's branch, if both are still where the caller
// saw them. A conflict leaves the merge in progress in into, to be resolved
// there, and is reported as a conflict.
func Merge(ctx context.Context, from, into, commit, intoCommit string) (proto.MergeResult, error) {
	var res proto.MergeResult
	s, err := MergePreview(ctx, from, into)
	if err != nil {
		return res, err
	}
	if s.Commit != commit || s.IntoCommit != intoCommit {
		return res, coded(proto.CodeConflict, "a branch moved since you were asked; look again")
	}
	if s.Blocked != "" {
		return res, coded(proto.CodeConflict, s.Blocked)
	}
	message := "Merge branch '" + s.Branch + "' into " + s.Into
	err = gitx.WriteIndex(into, "", "merge", "--no-ff", "--no-edit", "-m", message, commit)
	if err != nil {
		if list, lerr := Conflicts(ctx, into); lerr == nil && len(list.Files) > 0 {
			res.Conflicts = list.Files
			return res, nil
		}
		return res, gitFailed(err)
	}
	if res.Commit, err = line(ctx, into, "rev-parse", "HEAD"); err != nil {
		return res, err
	}
	return res, nil
}
