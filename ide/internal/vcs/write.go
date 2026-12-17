package vcs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/heldfile"
)

// selected checks paths and returns the checkout's status with the change of
// each path.
func selected(ctx context.Context, dir string, paths []string) (proto.StatusResult, []proto.Change, error) {
	var none proto.StatusResult
	if len(paths) == 0 {
		return none, nil, coded(proto.CodeInvalid, "no files were chosen")
	}
	for _, p := range paths {
		if err := checkPath(p); err != nil {
			return none, nil, err
		}
	}
	st, err := changesOf(ctx, dir)
	if err != nil {
		return st, nil, err
	}
	changes, err := pick(st.Changes, paths)
	return st, changes, err
}

// pick is the changes paths name, in their order. The old name of a chosen
// rename comes with that change and is not a change of its own. Each lookup
// is in a map: a whole change set can be tens of thousands of files.
func pick(all []proto.Change, paths []string) ([]proto.Change, error) {
	// A path can be listed twice, as a delete staged and the file again
	// untracked; the first is the one meant, as status orders them.
	byPath := make(map[string]proto.Change, len(all))
	for _, c := range all {
		if _, ok := byPath[c.Path]; !ok {
			byPath[c.Path] = c
		}
	}
	chosen := make(map[string]bool, len(paths))
	for _, p := range paths {
		chosen[p] = true
	}
	renamedFrom := map[string]bool{}
	for _, c := range all {
		if c.From != "" && chosen[c.Path] {
			renamedFrom[c.From] = true
		}
	}
	changes := make([]proto.Change, 0, len(paths))
	for _, p := range paths {
		c, ok := byPath[p]
		switch {
		case !ok && renamedFrom[p]:
			continue
		case !ok:
			return nil, coded(proto.CodeConflict, p+" has no changes any more")
		}
		changes = append(changes, c)
	}
	return changes, nil
}

// specs is the paths of the changes, a rename's old name included, as git reads
// them from stdin. keep leaves one out when it reports false.
func specs(changes []proto.Change, keep func(proto.Change, string) bool) string {
	var b strings.Builder
	for _, c := range changes {
		for _, p := range []string{c.Path, c.From} {
			if p != "" && keep(c, p) {
				b.WriteString(literal(p))
				b.WriteByte(0)
			}
		}
	}
	return b.String()
}

func onStdin(args ...string) []string {
	return append(args, "--pathspec-from-file=-", "--pathspec-file-nul")
}

// addable reports whether git add takes the path: it refuses one that is
// neither in the working tree nor in the index, as a staged deletion or the old
// name of a staged rename is.
func addable(c proto.Change, path string) bool {
	if path == c.From {
		return c.Index != "R"
	}
	return !(c.Index == "D" && c.Worktree == ".")
}

func stage(dir string, changes []proto.Change) error {
	if spec := specs(changes, addable); spec != "" {
		return gitFailed(gitx.WriteIndex(dir, spec, onStdin("add", "--all")...))
	}
	return nil
}

// Stage adds the paths, as they are in the working tree, to the index.
func Stage(ctx context.Context, dir string, paths []string) error {
	_, changes, err := selected(ctx, dir, paths)
	if err != nil {
		return err
	}
	// git add marks a conflict resolved whatever the file holds. Resolve
	// looks for markers first.
	for _, c := range changes {
		if c.Conflict {
			return coded(proto.CodeConflict, c.Path+" has an unresolved merge conflict; resolve it first")
		}
	}
	return stage(dir, changes)
}

// staged reports whether a change has something in the index that differs
// from the last commit.
func staged(c proto.Change) bool {
	return c.Index != "" && c.Index != " " && c.Index != "." && c.Index != "?"
}

// Unstage takes the paths out of the index back to the last commit, and leaves
// the working tree as it is. A file that is not in the last commit becomes
// untracked; the old name of a staged rename comes back into the index.
func Unstage(ctx context.Context, dir string, paths []string) error {
	st, changes, err := selected(ctx, dir, paths)
	if err != nil {
		return err
	}
	for _, c := range changes {
		switch {
		case c.Conflict:
			return coded(proto.CodeConflict, c.Path+" has an unresolved merge conflict; resolve it first")
		case !staged(c):
			return coded(proto.CodeConflict, c.Path+" has nothing staged")
		}
	}
	spec := specs(changes, func(proto.Change, string) bool { return true })
	args := []string{"restore", "--source=HEAD", "--staged"}
	if st.Head == "" {
		// Nothing to restore from: what is staged is all there is. --cached
		// leaves the file on disk.
		args = []string{"rm", "--cached", "--force", "--quiet"}
	}
	return gitFailed(gitx.WriteIndex(dir, spec, onStdin(args...)...))
}

// Commit records the paths as they are in the working tree, and nothing else
// that may be staged. It fails with a conflict when expectedHead is set and the
// branch has moved from it. The repository's hooks run.
func Commit(ctx context.Context, dir string, paths []string, message, expectedHead string) (proto.CommitResult, error) {
	return commit(ctx, dir, paths, message, expectedHead, false, false)
}

// CommitStaged is Commit of what is staged of the paths: a path with
// something staged goes as it is in the index, its unstaged changes left in
// the working tree, and a path with nothing staged goes whole. Whatever else
// is staged stays staged and out of the commit. With amend it is Amend so.
func CommitStaged(ctx context.Context, dir string, paths []string, message, expectedHead string, amend bool) (proto.CommitResult, error) {
	if amend {
		if err := amendable(expectedHead); err != nil {
			return proto.CommitResult{}, err
		}
	}
	return commit(ctx, dir, paths, message, expectedHead, amend, true)
}

// Amend replaces the last commit, expectedHead, with one that has message and
// also the paths as they are in the working tree. With no paths only the
// message changes. A merge or cherry-pick in progress is finished with Commit,
// and a rebase is continued; none is amended.
func Amend(ctx context.Context, dir string, paths []string, message, expectedHead string) (proto.CommitResult, error) {
	if err := amendable(expectedHead); err != nil {
		return proto.CommitResult{}, err
	}
	return commit(ctx, dir, paths, message, expectedHead, true, false)
}

// amendable refuses an amend that names no commit. commit refuses one with an
// operation under way, from the same read that checks the repository's config.
func amendable(expectedHead string) error {
	if expectedHead == "" {
		return coded(proto.CodeInvalid, "an amend names the commit it replaces")
	}
	return nil
}

func commit(ctx context.Context, dir string, paths []string, message, expectedHead string, amend, ofIndex bool) (proto.CommitResult, error) {
	var res proto.CommitResult
	if strings.TrimSpace(message) == "" {
		return res, coded(proto.CodeInvalid, "the commit message is empty")
	}
	// A commit runs the signing program the repository names, so the
	// repository's own config is checked as for any write.
	_, op, err := writing(ctx, dir)
	if err != nil {
		return res, err
	}
	if amend && op != "" {
		return res, coded(proto.CodeConflict, "a "+string(op)+" is in progress: finish or abort it before amending")
	}
	var st proto.StatusResult
	var changes []proto.Change
	if op == proto.OperationRebase {
		return res, coded(proto.CodeConflict, "a rebase is under way: continue it, and it commits")
	}
	// git commits a stopped merge, cherry-pick or revert whole. A bisect
	// stops nothing, and a commit then is like any other.
	whole := op == proto.OperationMerge || op == proto.OperationCherryPick || op == proto.OperationRevert
	if len(paths) == 0 && (amend || whole) {
		// A merge resolved to our side changes no file, and is committed all
		// the same. What is staged is refused below.
		st, err = changesOf(ctx, dir)
	} else {
		st, changes, err = selected(ctx, dir, paths)
	}
	if err != nil {
		return res, err
	}
	if expectedHead != "" && expectedHead != st.Head {
		return res, coded(proto.CodeConflict, "the branch has a new commit since the changes were listed")
	}
	if len(paths) == 0 {
		if err := unresolved(st.Changes); err != nil {
			return res, err
		}
	}
	if err := unresolved(changes); err != nil {
		return res, err
	}
	// git commit --only refuses a rename that changes only the case of a
	// name, as an alias of the old one, so such a commit is of the index.
	caseOnly := slices.ContainsFunc(changes, func(c proto.Change) bool {
		return c.From != "" && c.From != c.Path && strings.EqualFold(c.From, c.Path)
	})
	// A stopped operation is committed whole, from the index, either way.
	ofIndex = ofIndex && !whole && len(changes) > 0
	if (whole || caseOnly) && !ofIndex {
		// git commits a merge whole: it refuses a list of paths. So nothing
		// staged may be left out of the list. This is asked before anything is
		// staged, so that a refusal leaves the index as it was.
		why := "a " + string(op) + " is committed whole"
		if !whole {
			why = "a rename of only the case of a name is committed with everything staged"
		}
		if err := stagedLeftOut(st.Changes, paths, why); err != nil {
			return res, err
		}
	}
	// A commit of the index stages in its copy (commitOfIndex), and leaves
	// the checkout's index as it was should the commit fail.
	if !ofIndex {
		if err := stage(dir, changes); err != nil {
			return res, err
		}
	}
	// The message goes in a file: stdin carries the paths, and a command line
	// has room for neither.
	file, err := messageFile(message)
	if err != nil {
		return res, err
	}
	defer os.Remove(file)
	write := func() error {
		stdin, args := commitArgs(file, changes, amend, whole, caseOnly)
		return gitx.WriteIndex(dir, stdin, args...)
	}
	if ofIndex {
		write = func() error { return commitOfIndex(ctx, dir, st, changes, file, amend) }
	}
	committing(dir)
	if err := write(); err != nil {
		// git answers this with the whole of git status, which can read as if
		// there were something to commit: a file listed as changed may differ
		// only in what git normalizes away, such as line endings.
		if len(changes) > 0 && nothingStaged(ctx, dir, changes) {
			return res, coded(proto.CodeGit, "Git found nothing to commit in the files you ticked.")
		}
		if hookStopped(ctx, dir, err) {
			return res, &proto.Error{Code: proto.CodeGit, Message: hookStoppedMessage, Detail: strings.Join(detailOf(gitx.ErrorOutput(err)), "\n")}
		}
		return res, gitFailed(err)
	}
	head, err := gitx.ReadOnly(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return res, gitFailed(err)
	}
	res.Commit = strings.TrimSpace(head)
	if amend {
		return res, amendedExpected(ctx, dir, res.Commit, expectedHead)
	}
	return res, nil
}

// commitOfIndex commits, with the message in file, the index as it is for
// the changes and as the last commit has it for every other path. git commit
// with paths takes them from the working tree, and without takes the whole
// index, so it commits a copy of the index from which what else is staged
// is taken out, and the checkout's index keeps it staged.
//
// A file with nothing staged goes whole: it is staged in the checkout's own
// index first, and the copy made after, so that the index already holds
// what the commit does. A host stopped (killed, a power cut) once git has
// committed then leaves an index that agrees with the new commit; staged
// after the commit, the file would read as staged back to what it was, and
// committing that would undo it. Stopped before, the file is left staged,
// which is what was asked. A commit that fails puts its entry back.
func commitOfIndex(ctx context.Context, dir string, st proto.StatusResult, changes []proto.Change, file string, amend bool) (err error) {
	whole := slices.DeleteFunc(slices.Clone(changes), staged)
	if spec := specs(whole, addable); spec != "" {
		if err := gitx.WriteIndex(dir, spec, onStdin("add", "--all")...); err != nil {
			return gitFailed(err)
		}
		defer func() {
			if err != nil {
				_ = unstage(dir, st.Head, specs(whole, func(proto.Change, string) bool { return true }))
			}
		}()
	}
	stopAt("staged")
	index, done, err := gitx.CopiedIndex(ctx, dir)
	if err != nil {
		return gitFailed(err)
	}
	defer done()
	chosen := map[string]bool{}
	for _, c := range changes {
		chosen[c.Path], chosen[c.From] = true, c.From != ""
	}
	var others []proto.Change
	for _, c := range st.Changes {
		if staged(c) && !chosen[c.Path] {
			others = append(others, c)
		}
	}
	if spec := specs(others, func(_ proto.Change, p string) bool { return !chosen[p] }); spec != "" {
		if err := gitx.WriteIndexIn(dir, index, spec, onStdin(unstageArgs(st.Head)...)...); err != nil {
			return err
		}
	}
	args := []string{"commit", "-F", file}
	if amend {
		args = append(args, "--amend")
	}
	if err := gitx.WriteIndexIn(dir, index, "", args...); err != nil {
		return err
	}
	stopAt("committed")
	return nil
}

// stopAt runs between the steps of a write that takes more than one, named
// by step: a test stops there, as a crash would. A commit of what is staged
// has "staged" once the files taken whole are staged and "committed" once
// git has committed; making a worktree "pending" once it is recorded and
// "added" once git has made it, and a set "member" before each one after
// the first.
var stopAt = func(step string) {}

// unstageArgs is the git command that takes the paths it reads back to the
// last commit, head, in an index: removed from it on a branch with none.
func unstageArgs(head string) []string {
	if head == "" {
		return []string{"rm", "--cached", "--force", "--quiet"}
	}
	return []string{"restore", "--source=HEAD", "--staged"}
}

// unstage takes the paths of spec in the checkout's index back to the last
// commit, head.
func unstage(dir, head, spec string) error {
	return gitx.WriteIndex(dir, spec, onStdin(unstageArgs(head)...)...)
}

// unresolved refuses a commit of changes that hold a merge conflict.
func unresolved(changes []proto.Change) error {
	for _, c := range changes {
		if c.Conflict {
			return coded(proto.CodeGit, c.Path+" has an unresolved merge conflict")
		}
	}
	return nil
}

// stagedLeftOut refuses a commit that git makes of the whole index when
// something staged is not among paths; why says why it is made whole.
func stagedLeftOut(changes []proto.Change, paths []string, why string) error {
	for _, c := range changes {
		if staged(c) && !slices.Contains(paths, c.Path) {
			return coded(proto.CodeConflict, why+": select "+c.Path+" too, or unstage it")
		}
	}
	return nil
}

// commitArgs is how git commit is run: the pathspecs it reads on stdin, if
// any, and its arguments. A stopped merge, cherry-pick or revert is committed
// whole and is never amended; a rename of only a name's case is committed
// from the index; an amend of the message alone is --only with no paths,
// which keeps the commit's files and leaves whatever is staged out; anything
// else is --only the changes.
func commitArgs(file string, changes []proto.Change, amend, whole, caseOnly bool) (stdin string, args []string) {
	if whole {
		return "", []string{"commit", "-F", file}
	}
	args = []string{"commit", "-F", file}
	if !caseOnly {
		args = append(args, "--only")
	}
	if amend {
		args = append(args, "--amend")
	}
	if caseOnly || len(changes) == 0 {
		return "", args
	}
	all := func(proto.Change, string) bool { return true }
	return specs(changes, all), onStdin(args...)
}

// committing is called just before git commit runs, for a test to move the
// branch in the gap between checking it and committing.
var committing = func(dir string) {}

// amendedExpected checks that the amend that made commit replaced expected.
// The branch is checked before git commit runs, and something else, such as
// an agent in a terminal, may commit in between; git then amends that commit
// instead. Then the branch is put back to the commit git replaced, if it has
// not moved again, and the amend is refused: what it took in stays staged.
func amendedExpected(ctx context.Context, dir, commit, expected string) error {
	parents := func(rev string) string {
		out, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--end-of-options", rev+"^@")
		if err != nil {
			return "?" + rev
		}
		return strings.TrimSpace(out)
	}
	if parents(commit) == parents(expected) {
		return nil
	}
	conflict := coded(proto.CodeConflict, "the branch had a new commit when the amend ran, so it amended that one instead")
	out, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD@{1}")
	replaced := strings.TrimSpace(out)
	if err != nil || !commitID.MatchString(replaced) || parents(replaced) != parents(commit) {
		return coded(proto.CodeConflict, "the branch had a new commit when the amend ran, so it amended that one instead: git reflog has the commit it replaced")
	}
	if err := gitx.WriteIndex(dir, "", "update-ref", "-m", "flockdeck: undo an amend of a commit that was not shown", "HEAD", replaced, commit); err != nil {
		return coded(proto.CodeConflict, "the branch had a new commit when the amend ran, so it amended that one instead, and moved again: git reflog has the commit it replaced")
	}
	return conflict
}

// nothingStaged reports whether none of the changes differs from HEAD in the
// index. It is false when git cannot say.
func nothingStaged(ctx context.Context, dir string, changes []proto.Change) bool {
	// reads no working tree: --cached.
	out, err := gitx.ReadOnly(ctx, dir, "diff", "--cached", "--name-only", "--no-renames", "--relative", "-z", "HEAD")
	if err != nil {
		return false
	}
	staged := strings.Split(out, "\x00")
	return !slices.ContainsFunc(changes, func(c proto.Change) bool {
		return slices.Contains(staged, c.Path) || c.From != "" && slices.Contains(staged, c.From)
	})
}

func messageFile(message string) (string, error) {
	f, err := os.CreateTemp("", "flockdeck-commit-*")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(message)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// Revert returns the paths to the last commit. An untracked file is deleted.
// A file that is not in the last commit for another reason (added, copied or
// the new name of a rename) is only taken out of the index: it stays on disk.
func Revert(ctx context.Context, dir string, paths []string) error {
	if _, err := writesFiles(ctx, dir); err != nil {
		return err
	}
	st, changes, err := selected(ctx, dir, paths)
	if err != nil {
		return err
	}
	for _, c := range changes {
		for _, p := range []string{c.Path, c.From} {
			if p == "" {
				continue
			}
			if err := plainTarget(dir, strings.TrimSuffix(p, "/")); err != nil {
				return err
			}
		}
	}
	inHead := func(path string) bool {
		if st.Head == "" {
			return false
		}
		_, err := gitx.ReadOnly(ctx, dir, "cat-file", "-e", "HEAD:./"+path)
		return err == nil
	}
	var tracked, staged, added, deleted strings.Builder
	var untracked []string
	for _, c := range changes {
		switch {
		case c.Index == "?":
			untracked = append(untracked, c.Path)
		case inHead(c.Path):
			tracked.WriteString(literal(c.Path) + "\x00")
		default:
			added.WriteString(literal(c.Path) + "\x00")
			// Deleted since it was staged: the index holds the only copy.
			if c.Worktree == "D" {
				deleted.WriteString(literal(c.Path) + "\x00")
			}
		}
		if (c.Index == "R" || c.Worktree == "R") && c.From != "" {
			// A file made again under the old name is not written over.
			if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(c.From))); errors.Is(err, os.ErrNotExist) {
				tracked.WriteString(literal(c.From) + "\x00")
			} else {
				staged.WriteString(literal(c.From) + "\x00")
			}
		}
	}
	for _, step := range []struct {
		spec string
		args []string
	}{
		{deleted.String(), []string{"restore", "--worktree"}},
		{added.String(), []string{"rm", "--cached", "--force", "--quiet"}},
		{staged.String(), []string{"restore", "--source=HEAD", "--staged"}},
		{tracked.String(), []string{"restore", "--source=HEAD", "--staged", "--worktree"}},
	} {
		if step.spec == "" {
			continue
		}
		if err := gitx.WriteIndex(dir, step.spec, onStdin(step.args...)...); err != nil {
			return gitFailed(err)
		}
	}
	if len(untracked) > 0 {
		// Asked before anything is deleted: a folder that holds nothing git
		// tracks is listed whole, with a trailing slash.
		var newFolders []string
		if out, err := gitx.ReadOnly(ctx, dir, "ls-files", "-z", "--others", "--directory", "--exclude-standard"); err == nil {
			for _, p := range strings.Split(out, "\x00") {
				if strings.HasSuffix(p, "/") {
					newFolders = append(newFolders, p)
				}
			}
		}
		isNew := func(folder string) bool {
			folder = filepath.ToSlash(folder) + "/"
			return slices.ContainsFunc(newFolders, func(f string) bool { return strings.HasPrefix(folder, f) })
		}
		// A root, so that a folder swapped for a link cannot lead outside.
		root, err := os.OpenRoot(dir)
		if err != nil {
			return gitFailed(err)
		}
		defer root.Close()
		for _, p := range untracked {
			name := filepath.FromSlash(strings.TrimSuffix(p, "/"))
			// Windows refuses while another program has the file open.
			if err := heldfile.Retry(func() error { return root.Remove(name) }); heldfile.Is(err) {
				return coded(proto.CodeConflict, "could not delete "+p+": "+heldfile.Why+". Close it or wait a moment, then try again.")
			} else if err != nil {
				return coded(proto.CodeInvalid, "could not delete "+p)
			}
			// The folders it was made in go too, while nothing else is in
			// them: git lists no folder of its own, so one left empty would
			// stay in the tree with nothing to revert. Only a folder git
			// listed as untracked: one whose tracked files were deleted
			// stays, as the commit has it.
			for dir := filepath.Dir(name); dir != "." && isNew(dir); dir = filepath.Dir(dir) {
				if root.Remove(dir) != nil {
					break
				}
			}
		}
	}
	return nil
}

// hookStoppedMessage is a commit's failure when a hook of the repository's
// stopped it. git adds nothing of its own, so what the hook printed was all
// there was to read, with no word of where it came from.
const hookStoppedMessage = "A hook in this repository stopped the commit. Fix what it reports below, then commit again."

// hookStopped reports whether a commit in dir that failed with err was
// stopped by one of the repository's hooks: git said nothing fatal of its
// own, it did not run out of time, and there is a hook that runs before a
// commit.
func hookStopped(ctx context.Context, dir string, err error) bool {
	// A commit given up on at its deadline was stopped by the wait.
	if errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	for _, line := range strings.Split(gitx.ErrorOutput(err), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "fatal:") {
			return false
		}
	}
	return gitx.CommitHooks(ctx, dir)
}
