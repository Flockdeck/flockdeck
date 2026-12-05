package vcs

// Merging a checkout's branch into the project's own checkout. The caller names
// both commits it showed the user, and only those are merged.

import (
	"context"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/radar"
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
	if s.Commits > 0 {
		s.Conflicts = predicted(ctx, into, s.IntoCommit, s.Commit)
	}
	return s, nil
}

// predicted are the files git would leave conflicted if theirs were merged into
// ours, found without touching a working tree. It is only a warning, so any
// failure says nothing.
func predicted(ctx context.Context, dir, ours, theirs string) []string {
	common, err := gitx.CommonDir(dir)
	if err != nil {
		return nil
	}
	scratch, err := gitx.NewScratch(common)
	if err != nil {
		return nil
	}
	defer scratch.Close()
	paths, clean, err := radar.Predict(ctx, dir, scratch, ours, theirs)
	if err != nil || clean {
		return nil
	}
	return paths
}

func merging(ctx context.Context, dir string) bool {
	_, err := gitx.ReadOnly(ctx, dir, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil
}

// AbortMerge puts the checkout back as it was before the merge under way.
func AbortMerge(ctx context.Context, dir string) error {
	if _, err := repo(ctx, dir); err != nil {
		return err
	}
	if !merging(ctx, dir) {
		return coded(proto.CodeConflict, "no merge is under way")
	}
	return gitFailed(gitx.WriteIndex(dir, "", "merge", "--abort"))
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
