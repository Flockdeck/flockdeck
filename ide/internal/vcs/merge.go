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
	"slices"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/diskfile"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/heldfile"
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

// place is where a checkout stands, as at reads it.
type place struct {
	branch string // empty when detached
	commit string
	// prefix is the checkout's folder inside its repository, as repo says it.
	prefix string
	// common is the repository's git directory, as gitx.CommonDir says it,
	// or "" when that could not be read.
	common string
	// mergeHead is where git keeps the checkout's MERGE_HEAD, and tables
	// says the repository keeps it in reftable instead (see markSet).
	mergeHead string
	tables    bool
}

// merging says whether a merge is under way in the checkout dir, which p is.
func (p place) merging(ctx context.Context, dir string) bool {
	return markSet(ctx, dir, p.mergeHead, "MERGE_HEAD", true, p.tables)
}

// at is where the checkout dir stands. The commit, the branch, the folder's
// place in its repository and the git directory are asked in the one run
// that checks the folder is a repository, so what follows need not ask again,
// and so is where a merge under way would be marked. HEAD's full name is
// HEAD itself when it is detached. A HEAD with no commit fails the run, as
// --verify did; without the "--", a file named HEAD beside such a HEAD would
// be taken as a path and the run would pass.
func at(ctx context.Context, dir string) (place, error) {
	prefix, answers, err := repoAsking(ctx, dir, "--git-common-dir", "--git-path", "MERGE_HEAD", "HEAD", "--symbolic-full-name", "HEAD", "--")
	if err != nil {
		return place{}, err
	}
	p := place{prefix: prefix}
	if len(answers) > 3 {
		p.common, _ = gitx.CommonDirFrom(dir, answers[0])
		p.tables = inReftable(dir, answers[0])
		p.mergeHead = answers[1]
		p.commit = strings.TrimSpace(answers[2])
		if b, ok := strings.CutPrefix(strings.TrimSpace(answers[3]), "refs/heads/"); ok {
			p.branch = b
		}
	}
	if !commitID.MatchString(p.commit) {
		return place{}, coded(proto.CodeGit, "git did not say which commit this checkout is on")
	}
	return p, nil
}

// MergePreview describes what merging from's branch into into's would take,
// with the branch's diff and the work not committed yet. Blocked is set when
// git alone says it cannot be done.
func MergePreview(ctx context.Context, from, into string) (proto.MergeState, error) {
	return mergePreview(ctx, from, into, true, false)
}

// MergePreviewIgnoringSpace is MergePreview with changes of whitespace alone
// left out of its diffs, as git diff --ignore-all-space leaves them: a file
// changed only in whitespace is not listed. Its hunks are not the branch's,
// so none of them can be undone.
func MergePreviewIgnoringSpace(ctx context.Context, from, into string) (proto.MergeState, error) {
	return mergePreview(ctx, from, into, true, true)
}

// MergeSummary is MergePreview without the diffs: their lists are empty, and
// git is not asked for them.
func MergeSummary(ctx context.Context, from, into string) (proto.MergeState, error) {
	return mergePreview(ctx, from, into, false, false)
}

func mergePreview(ctx context.Context, from, into string, diffs, ignoreSpace bool) (proto.MergeState, error) {
	s := proto.MergeState{DiffFiles: []proto.ReviewFile{}, UncommittedFiles: []proto.ReviewFile{}}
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
	// The status read below, the prediction and the merge itself would run
	// what into's own config names.
	if err := gitx.UnsafeWriteConfig(ctx, into); err != nil {
		return s, gitFailed(err)
	}
	// The commits each side has that the other lacks: the branch's are what
	// a merge takes, and with none of into's it can fast-forward.
	counts, err := line(ctx, from, "rev-list", "--left-right", "--count", s.IntoCommit+"..."+s.Commit, "--")
	if err != nil {
		return s, err
	}
	behind, ahead, ok := strings.Cut(counts, "\t")
	if !ok {
		return s, coded(proto.CodeGit, "git did not count the branch's commits: "+counts)
	}
	s.Commits, _ = strconv.Atoi(ahead)
	intoOnly, _ := strconv.Atoi(behind)
	switch {
	case s.Branch == "" || s.Into == "":
		s.Blocked = "A detached HEAD cannot be merged."
	case s.Branch == s.Into:
		s.Blocked = "This is the project's own checkout."
	case s.Commits == 0:
		s.Blocked = "There is nothing to merge."
	}
	if s.Subject, err = line(ctx, from, "log", "-1", "--no-show-signature", "--format=%s", s.Commit, "--"); err != nil {
		return s, err
	}
	span := s.IntoCommit + "..." + s.Commit
	numbers, err := line(ctx, from, branchStat(span)...)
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
	if diffs {
		if err := readDiffs(ctx, from, source.prefix, span, &s, ignoreSpace); err != nil {
			return s, err
		}
	}
	if s.Blocked == "" && target.merging(ctx, into) {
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
	if s.Blocked == "" && s.Commits > 0 {
		at, err := replacesUntracked(ctx, into, target.prefix, s.IntoCommit+"..."+s.Commit)
		if err != nil {
			return s, err
		}
		if at != "" {
			s.Blocked = s.Into + " has " + at + ", which git does not track there, and the merge would replace it. Move it aside first."
		}
	}
	if s.Commits > 0 {
		var err error
		if s.Conflicts, s.Regions, err = predicted(ctx, into, target.common, s.IntoCommit, s.Commit); err != nil {
			return s, err
		}
		s.FastForward = intoOnly == 0
	}
	return s, nil
}

// branchDiffArgs are the options of every diff of a branch that review
// shows or acts on: the merge preview's and the one UndoHunk checks a hunk
// against, so that the hunk shown is the hunk checked. Renames are found
// whatever diff.renames says, so the review's per-file counts, which ask for
// them too, pair with the patch file by file. The index lines name the
// blobs in full, which the window keys a file's viewed mark on. Paths are
// named from the top of the repository whatever diff.relative says, as git
// apply reads them; -c, as --no-relative is newer than the git supported.
// They are given commits only: a working tree is read with worktreeDiffArgs.
var branchDiffArgs = slices.Concat(diffGlobals, []string{diffCommits}, reviewFlags)

// worktreeDiffArgs are branchDiffArgs for a commit against the agent's
// working tree, through diff-index so the agent's index is left alone.
var worktreeDiffArgs = slices.Concat(diffGlobals, []string{diffWorktree}, reviewFlags)

// spaceFlags leave out changes of whitespace alone, for a review that hides them.
var spaceFlags = []string{"--ignore-all-space"}

var (
	diffGlobals = []string{"-c", "diff.relative=false", "--no-optional-locks"}
	reviewFlags = slices.Concat(diffFlags, []string{"--full-index"})
)

// branchStat are the arguments of a branch diff's per-file counts, with the
// options the patch has, one file to a line: renames are not paired, as the
// counts are read with no rename format. span is a range of commits.
func branchStat(span string, extra ...string) []string {
	return statArgs(branchDiffArgs, span, extra...) // reads no working tree: span is commits
}

// statArgs are the per-file counts of the diff that args, branchDiffArgs or
// worktreeDiffArgs, make of span.
func statArgs(args []string, span string, extra ...string) []string {
	return slices.Concat(args, []string{"--numstat", "--no-renames"}, extra, []string{span, "--"})
}

// branchDiff is the patch of span, of the paths given or of all, or cut when
// it is over limit bytes. span is a range of commits.
func branchDiff(ctx context.Context, dir, span string, limit int, paths ...string) (diff string, cut bool, err error) {
	// reads no working tree: span is a range of commits.
	args := append(append(append([]string{}, branchDiffArgs...), span, "--"), topLiterals(paths)...)
	diff, err = gitx.ReadOnlyCapped(ctx, dir, limit, args...)
	switch {
	case errors.Is(err, gitx.ErrTooLarge):
		return "", true, nil
	case err != nil:
		return "", false, gitFailed(err)
	}
	return diff, false, nil
}

// topLiterals are paths from the top of the repository, as git writes them in
// a diff, given as pathspecs that read them so from any folder.
func topLiterals(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, ":(top,literal)"+p)
	}
	return out
}

// predicted are the files git would leave conflicted if theirs were merged into
// ours, and the regions in them that conflict, found without touching a
// working tree. common is dir's git directory, "" when it could not be read.
// It is only a warning, so git refusing to say says nothing; but git giving no
// answer (see gitx.Unanswered) is an error, since a preview with no conflicts
// tells the user the merge is clean.
func predicted(ctx context.Context, dir, common, ours, theirs string) ([]string, []proto.ConflictRegion, error) {
	if common == "" {
		return nil, nil, nil
	}
	scratch, err := gitx.NewScratch(common)
	if err != nil {
		return nil, nil, nil
	}
	defer scratch.Close()
	paths, found, clean, err := radar.Explain(ctx, dir, scratch, ours, theirs)
	if err != nil || clean {
		return nil, nil, unanswered(err)
	}
	regions := make([]proto.ConflictRegion, 0, len(found))
	for _, r := range found {
		if len(regions) == proto.MaxConflictRegions {
			break
		}
		regions = append(regions, proto.ConflictRegion{Path: r.Path, Line: r.Line, Ours: r.Ours, Theirs: r.Theirs})
	}
	return paths, regions, nil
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
		if err != nil || !diskfile.Regular(info, filepath.Join(root.Name(), name)) || info.Size() > maxRename {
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
	// Windows refuses while a scanner, an indexer or an editor has name open.
	return heldfile.Retry(func() error { return root.Rename(tmp, name) })
}

// mergeMessage is the message git prepared for the merge under way, without
// its comment lines, or "" when there is none.
func mergeMessage(ctx context.Context, dir string) string {
	text, err := readGitFile(ctx, dir, "MERGE_MSG", 64<<10)
	if err != nil {
		return ""
	}
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// readDiffs puts the branch's diff over span, and the work not committed yet,
// in s, with ignoreSpace, leaving out changes of whitespace alone. prefix is
// from's folder in its repository, as repo says it.
func readDiffs(ctx context.Context, from, prefix, span string, s *proto.MergeState, ignoreSpace bool) error {
	var err error
	// reads no working tree: branch is read over span, a range of commits.
	branch, worktree := branchDiffArgs, worktreeDiffArgs
	if ignoreSpace {
		branch, worktree = slices.Concat(branch, spaceFlags), slices.Concat(worktree, spaceFlags)
	}
	// reads no working tree: span is a range of commits.
	if s.Diff, s.DiffFiles, s.DiffCut, err = reviewDiff(ctx, from, prefix, branch, span); err != nil {
		return err
	}
	// The agent's work not committed yet, read from the working tree, which
	// runs what the checkout's config names for its files.
	// Refused, only that part is left out: the branch can still be merged.
	if err := gitx.UnsafeReadConfig(ctx, from); err != nil {
		s.UncommittedHidden = "Work not committed yet is not shown: " + err.Error() + "."
		s.UncommittedFiles = []proto.ReviewFile{}
	} else if s.Uncommitted, s.UncommittedFiles, s.UncommittedCut, err = reviewDiff(ctx, from, prefix, worktree, s.Commit); err != nil {
		return err
	}
	return nil
}

// Merge merges commit into into's branch, if both are still where the caller
// saw them. A conflict leaves the merge in progress in into, to be resolved
// there, and is reported as a conflict. With fastForward, into's branch is
// moved to commit and no merge commit is made, which only a branch whose base
// is still into's commit allows.
func Merge(ctx context.Context, from, into, commit, intoCommit string, fastForward bool) (proto.MergeResult, error) {
	s, err := MergeSummary(ctx, from, into)
	if err != nil {
		return proto.MergeResult{}, err
	}
	return MergeSummarised(ctx, s, into, commit, intoCommit, fastForward)
}

// MergeSummarised is Merge for a caller that has just read s, the
// MergeSummary of the merge into into, and so need not have git asked again.
// Whatever the caller did since, into's commit is read once more just before
// the merge: git merges into whatever commit into is on, and the review was of
// s.IntoCommit.
func MergeSummarised(ctx context.Context, s proto.MergeState, into, commit, intoCommit string, fastForward bool) (proto.MergeResult, error) {
	var res proto.MergeResult
	switch {
	case s.IntoCommit != intoCommit && mergedIn(ctx, into, commit, s.IntoCommit):
		// Another device, or the terminal, merged it first.
		return res, coded(proto.CodeConflict, "the branch is already merged into "+s.Into+", so nothing was merged again")
	case s.Commit != commit:
		return res, coded(proto.CodeConflict, "the branch has new commits; review it again")
	case s.IntoCommit != intoCommit:
		return res, coded(proto.CodeConflict, s.Into+" has new commits since the review; review it again")
	}
	if s.Blocked != "" {
		return res, coded(proto.CodeConflict, s.Blocked)
	}
	if fastForward && !s.FastForward {
		return res, coded(proto.CodeConflict, s.Into+" has moved on since the branch started, so it cannot be fast-forwarded; merge it with a merge commit")
	}
	now, err := line(ctx, into, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return res, err
	}
	if now != s.IntoCommit {
		if mergedIn(ctx, into, commit, now) {
			return res, coded(proto.CodeConflict, "the branch is already merged into "+s.Into+", so nothing was merged again")
		}
		return res, coded(proto.CodeConflict, s.Into+" has new commits since the review; review it again")
	}
	message := "Merge branch '" + s.Branch + "' into " + s.Into
	how := []string{"--no-ff", "--no-edit", "-m", message}
	if fastForward {
		how = []string{"--ff-only"}
	}
	// Merged by commit id, so that what runs is what was shown.
	left, err := mayConflict(ctx, into, slices.Concat([]string{"merge"}, how, []string{commit})...)
	if err != nil {
		return res, err
	}
	if len(left.Conflicts) > 0 {
		nameTheirs(into, left.Conflicts, commit, s.Branch)
		res.Conflicts = left.Conflicts
		return res, nil
	}
	if res.Commit, err = line(ctx, into, "rev-parse", "HEAD"); err != nil {
		return res, err
	}
	return res, nil
}

// mergedIn says commit is already in head, the commit into is on.
func mergedIn(ctx context.Context, into, commit, head string) bool {
	_, err := gitx.ReadOnly(ctx, into, "merge-base", "--is-ancestor", "--end-of-options", commit, head)
	return err == nil
}

// replacesUntracked is a file the merge of span adds that is in into's working
// tree but not tracked there, or "", named from the top of the repository. git
// refuses to replace an untracked file but takes an ignored one, such as a
// .env, as its to overwrite. The merge takes in the whole branch, so a file
// outside into's folder counts as well. prefix is into's folder in its
// repository, as repo says it.
func replacesUntracked(ctx context.Context, into, prefix, span string) (string, error) {
	// prefix ends in a slash after each folder, so the top is that many
	// folders up from into, once a trailing separator is gone.
	top := filepath.Clean(into)
	for range strings.Count(prefix, "/") {
		top = filepath.Dir(top)
	}
	// The names are read from the top, whatever the repository's
	// diff.relative says.
	// reads no working tree: span is a range of commits.
	added, err := gitx.ReadOnly(ctx, top, "-c", "diff.relative=false", "diff", "--name-only", "-z", "--no-renames",
		"--no-ext-diff", "--no-textconv", "--diff-filter=A", span, "--")
	if err != nil {
		return "", gitFailed(err)
	}
	var there []string
	for _, p := range strings.Split(added, "\x00") {
		if p == "" {
			continue
		}
		if _, err := os.Lstat(filepath.Join(top, filepath.FromSlash(p))); err == nil {
			there = append(there, p)
		}
	}
	if len(there) == 0 {
		return "", nil
	}
	args := []string{"ls-files", "-z", "--"}
	for _, p := range there {
		args = append(args, literal(p))
	}
	listed, err := gitx.ReadOnly(ctx, top, args...)
	if err != nil {
		return "", gitFailed(err)
	}
	tracked := strings.Split(listed, "\x00")
	for _, p := range there {
		if !slices.Contains(tracked, p) {
			return p, nil
		}
	}
	return "", nil
}
