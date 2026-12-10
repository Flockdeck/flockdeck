package vcs

// Merging a checkout's branch into the project's own checkout. The caller names
// both commits it showed the user, and only those are merged.

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
	if s.Diff, s.DiffCut, err = mergeDiff(ctx, from, span, maxMergeDiff); err != nil {
		return s, err
	}
	if s.Blocked == "" && merging(ctx, into) {
		// Its conflicts and staged files would otherwise read as uncommitted
		// changes, or git's own refusal.
		s.Blocked = "A merge is already under way in " + s.Into + "; commit it or abort it first."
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

// mergeDiff is the patch for span, or cut when it is over limit bytes.
func mergeDiff(ctx context.Context, dir, span string, limit int) (diff string, cut bool, err error) {
	diff, err = gitx.ReadOnlyCapped(ctx, dir, limit, "diff", "--no-color", "--no-ext-diff", "--no-textconv", span, "--")
	switch {
	case errors.Is(err, gitx.ErrTooLarge):
		return "", true, nil
	case err != nil:
		return "", false, gitFailed(err)
	}
	return diff, false, nil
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

// maxRename is the largest conflicted file whose markers are renamed.
const maxRename = 8 << 20

// nameTheirs puts the branch's name on the conflict markers that git, given a
// commit id to merge, labelled with that id. It runs straight after the merge
// wrote them, and touches only marker lines that are exactly git's. A file that
// cannot be replaced keeps git's markers, which name the commit.
func nameTheirs(dir string, files []proto.ConflictFile, commit, branch string) {
	if branch == "" || strings.ContainsAny(branch, "\r\n") {
		return
	}
	// A root refuses a path that a linked folder takes out of the checkout.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	old := ">>>>>>> " + commit
	for _, f := range files {
		if !f.Ours || !f.Theirs {
			continue
		}
		name := filepath.FromSlash(f.Path)
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxRename {
			continue
		}
		b, err := root.ReadFile(name)
		if err != nil {
			continue
		}
		lines := strings.SplitAfter(string(b), "\n")
		changed := false
		for i, l := range lines {
			body := strings.TrimRight(l, "\r\n")
			if body == old {
				lines[i] = ">>>>>>> " + branch + l[len(body):]
				changed = true
			}
		}
		if changed {
			_ = replaceFile(root, name, []byte(strings.Join(lines, "")), info.Mode().Perm())
		}
	}
}

// replaceFile writes data beside name and renames it over name, so that name
// holds the old contents or the new ones and never part of either.
func replaceFile(root *os.Root, name string, data []byte, mode fs.FileMode) error {
	tmp := name + ".tmp-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp) // nothing to remove after the rename
	_, err = f.Write(data)
	if err := errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

// mergeMessage is the message git prepared for the merge under way, without
// its comment lines, or "" when there is none.
func mergeMessage(ctx context.Context, dir string) string {
	path, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--git-path", "MERGE_MSG")
	if err != nil {
		return ""
	}
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 64<<10 {
		return ""
	}
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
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
		return res, coded(proto.CodeConflict, "the branch has new commits; review it again")
	}
	if s.Blocked != "" {
		return res, coded(proto.CodeConflict, s.Blocked)
	}
	message := "Merge branch '" + s.Branch + "' into " + s.Into
	// Merged by commit id, so that what runs is what was shown.
	err = gitx.WriteIndex(into, "", "merge", "--no-ff", "--no-edit", "-m", message, commit)
	if err != nil {
		if list, lerr := Conflicts(ctx, into); lerr == nil && len(list.Files) > 0 {
			nameTheirs(into, list.Files, commit, s.Branch)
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
