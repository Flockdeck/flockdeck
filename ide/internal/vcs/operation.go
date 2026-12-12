package vcs

// Git operations that can stop part way for conflicts: a merge, a cherry-pick,
// a revert and a rebase. One that stops leaves its conflicts for the conflict view, and
// is then continued or aborted.

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// steps is how each operation is continued and aborted.
var steps = map[proto.Operation]struct{ continued, abort []string }{
	proto.OperationMerge:      {[]string{"merge", "--continue"}, []string{"merge", "--abort"}},
	proto.OperationCherryPick: {[]string{"cherry-pick", "--continue"}, []string{"cherry-pick", "--abort"}},
	proto.OperationRevert:     {[]string{"revert", "--continue"}, []string{"revert", "--abort"}},
	proto.OperationRebase:     {withRebase([]string{"rebase", "--continue"}), []string{"rebase", "--abort"}},
	// A bisect goes on by marking commits, and ends in Abort, by going back
	// where it started.
	proto.OperationBisect: {},
}

// operation is the operation under way in dir, or "" when there is none.
func operation(ctx context.Context, dir string) proto.Operation {
	out, err := gitx.ReadOnly(ctx, dir, append([]string{"rev-parse"}, operationArgs()...)...)
	if err != nil {
		return ""
	}
	return operationFrom(ctx, dir, strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n"))
}

// operationArgs are the rev-parse options that ask where git keeps each of
// operationMarks. Changes reads the operation with every status, so git is
// asked once, with the status's other questions, and the marks are looked for
// on disk.
func operationArgs() []string {
	args := []string{"--git-common-dir"}
	for _, m := range operationMarks {
		args = append(args, "--git-path", m.name)
	}
	return args
}

// operationFrom is the operation under way in dir, from git's answers to
// operationArgs.
func operationFrom(ctx context.Context, dir string, answers []string) proto.Operation {
	if len(answers) < len(operationMarks)+1 {
		return ""
	}
	at := func(p string) string {
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		return p
	}
	exists := func(p string) bool {
		_, err := os.Stat(p)
		return err == nil
	}
	// A repository that keeps its refs in reftable keeps CHERRY_PICK_HEAD
	// and REVERT_HEAD in its tables, not as files: there git is asked.
	reftable := exists(filepath.Join(at(answers[0]), "reftable"))
	for i, m := range operationMarks {
		if exists(at(answers[i+1])) {
			return m.op
		}
		if m.ref && reftable {
			if _, err := gitx.ReadOnly(ctx, dir, "rev-parse", "-q", "--verify", m.name); err == nil {
				return m.op
			}
		}
	}
	return ""
}

// operationMarks are what git keeps in its folder while each operation is
// under way, in the order they are looked for. A rebase that replays a merge
// has MERGE_HEAD too, so it comes first; an operation that stopped during a
// bisect is the one to finish, so the bisect comes last. ref marks a ref
// rather than a file or folder of git's.
var operationMarks = []struct {
	op   proto.Operation
	name string
	ref  bool
}{
	{proto.OperationRebase, "rebase-merge", false},
	{proto.OperationRebase, "rebase-apply", false},
	{proto.OperationMerge, "MERGE_HEAD", true},
	{proto.OperationCherryPick, "CHERRY_PICK_HEAD", true},
	{proto.OperationRevert, "REVERT_HEAD", true},
	{proto.OperationBisect, "BISECT_START", false},
}

func gitPathExists(ctx context.Context, dir, name string) bool {
	path, err := gitPath(ctx, dir, name)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// readGitFile reads a file git keeps for dir: a bisect's start point, a
// prepared message, a todo list. Anything that writes .git can write these, so
// a file over max bytes is refused whole rather than read in part, where a
// check of it could miss what comes after the cut. A missing file's error
// wraps fs.ErrNotExist.
func readGitFile(ctx context.Context, dir, name string, max int) (string, error) {
	path, err := gitPath(ctx, dir, name)
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	switch {
	case err != nil:
		return "", err
	case len(b) > max:
		return "", coded(proto.CodeConflict, fmt.Sprintf("git's %s is larger than Flockdeck reads; finish this in a terminal", name))
	}
	return string(b), nil
}

// gitPath is where git keeps name for dir, as an absolute path.
func gitPath(ctx context.Context, dir, name string) (string, error) {
	path, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--git-path", name)
	if err != nil {
		return "", gitFailed(err)
	}
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return path, nil
}

// startsOperation checks a command that writes the working tree and must not
// start while another operation is under way.
func startsOperation(ctx context.Context, dir string) error {
	if err := writesFiles(ctx, dir); err != nil {
		return err
	}
	if op := operation(ctx, dir); op != "" {
		return coded(proto.CodeConflict, "a "+string(op)+" is under way; continue it or abort it first")
	}
	return nil
}

// underWay checks a command that goes on with, or abandons, the operation
// under way, and says which one that is. what is the verb for the refusal
// when there is none.
func underWay(ctx context.Context, dir, what string) (proto.Operation, error) {
	if err := writesFiles(ctx, dir); err != nil {
		return "", err
	}
	op := operation(ctx, dir)
	if op == "" {
		return "", coded(proto.CodeConflict, "nothing is under way to "+what)
	}
	return op, nil
}

// stopped is how an operation that git ran ended: with the conflicts it left,
// or with err when it failed for another reason.
func stopped(ctx context.Context, dir string, err error) (proto.OperationResult, error) {
	if err == nil {
		return proto.OperationResult{}, nil
	}
	if list, lerr := Conflicts(ctx, dir); lerr == nil && len(list.Files) > 0 {
		return proto.OperationResult{Conflicts: list.Files}, nil
	}
	return proto.OperationResult{}, gitFailed(err)
}

// mayConflict runs a git command that can stop for conflicts, and says how it
// ended. Each conflict block also holds the lines both sides started from, so
// that the conflict view can show all three.
func mayConflict(ctx context.Context, dir string, args ...string) (proto.OperationResult, error) {
	return stopped(ctx, dir, gitx.WriteIndex(dir, "", withBase(args)...))
}

// withBase puts the setting that keeps the common ancestor in conflict blocks
// ahead of a git command.
func withBase(args []string) []string {
	return append([]string{"-c", "merge.conflictStyle=diff3"}, args...)
}

// withRebase puts gitx.RebaseConfig ahead of a rebase.
func withRebase(args []string) []string {
	return append(append([]string{}, gitx.RebaseConfig...), args...)
}

// Abort puts the checkout back as it was before the operation under way.
func Abort(ctx context.Context, dir string) error {
	op, err := underWay(ctx, dir, "abort")
	if err != nil {
		return err
	}
	if op == proto.OperationBisect {
		// Given where to go, git does not read BISECT_START itself.
		back, err := bisectStartPoint(ctx, dir)
		if err != nil {
			return err
		}
		return gitFailed(gitx.WriteIndex(dir, "", "bisect", "reset", back))
	}
	return gitFailed(gitx.WriteIndex(dir, "", steps[op].abort...))
}

// Continue goes on with the operation under way once its conflicts are
// resolved. A rebase may stop again at a later commit.
func Continue(ctx context.Context, dir string) (proto.OperationResult, error) {
	op, err := underWay(ctx, dir, "continue")
	if err != nil {
		return proto.OperationResult{}, err
	}
	if op == proto.OperationBisect {
		return proto.OperationResult{}, coded(proto.CodeConflict, "a bisect goes on by marking commits good or bad")
	}
	if list, err := Conflicts(ctx, dir); err != nil {
		return proto.OperationResult{}, err
	} else if len(list.Files) > 0 {
		return proto.OperationResult{}, coded(proto.CodeConflict, list.Files[0].Path+" has an unresolved conflict")
	}
	if err := checkResume(ctx, dir, op); err != nil {
		return proto.OperationResult{}, err
	}
	return mayConflict(ctx, dir, steps[op].continued...)
}

// CherryPick applies the changes of one commit to the checkout's branch as a
// new commit.
func CherryPick(ctx context.Context, dir, commit string) (proto.OperationResult, error) {
	return applyCommit(ctx, dir, commit, proto.OperationCherryPick)
}

// RevertCommit adds a commit to the checkout's branch that undoes the changes
// of one commit.
func RevertCommit(ctx context.Context, dir, commit string) (proto.OperationResult, error) {
	return applyCommit(ctx, dir, commit, proto.OperationRevert)
}

// applyCommit runs a cherry-pick or a revert of one commit, which may stop for
// conflicts.
func applyCommit(ctx context.Context, dir, commit string, op proto.Operation) (proto.OperationResult, error) {
	var none proto.OperationResult
	if err := startsOperation(ctx, dir); err != nil {
		return none, err
	}
	id, err := commitOf(ctx, dir, commit)
	if err != nil {
		return none, err
	}
	// git would need to be told which parent a merge is a change from.
	if parents, err := line(ctx, dir, "rev-list", "--parents", "-n", "1", id); err != nil {
		return none, err
	} else if len(strings.Fields(parents)) > 2 {
		return none, coded(proto.CodeInvalid, "a merge commit cannot be used for a "+string(op))
	}
	// A full id: neither command takes --end-of-options.
	res, err := mayConflict(ctx, dir, string(op), "--no-edit", id)
	if err != nil && operation(ctx, dir) == op {
		// Stopped with nothing to resolve, as when its changes are here
		// already: nothing was changed, so nothing is left under way.
		_ = gitx.WriteIndex(dir, "", steps[op].abort...)
	}
	return res, err
}

// Reset moves the checkout's branch back to commit, which HEAD must hold, if
// HEAD is still expectedHead. The commits after it leave the branch; their
// changes stay staged with soft, or in the working tree only with mixed. The
// working tree is not changed, so no file is written over.
func Reset(ctx context.Context, dir, commit string, mode proto.ResetMode, expectedHead string) error {
	if mode != proto.ResetSoft && mode != proto.ResetMixed {
		return coded(proto.CodeInvalid, "a reset is soft or mixed")
	}
	if err := startsOperation(ctx, dir); err != nil {
		return err
	}
	id, err := commitOf(ctx, dir, commit)
	if err != nil {
		return err
	}
	head, err := line(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return gitFailed(err)
	}
	if expectedHead == "" || head != expectedHead {
		return coded(proto.CodeConflict, "the branch has a new commit since the log was listed")
	}
	if _, err := gitx.ReadOnly(ctx, dir, "merge-base", "--is-ancestor", "--end-of-options", id, head); err != nil {
		return coded(proto.CodeInvalid, "the branch checked out does not hold that commit")
	}
	// A full id, then "--" so that it is never read as a path.
	return gitFailed(gitx.WriteIndex(dir, "", "reset", "--quiet", "--"+string(mode), id, "--"))
}

// Integrate merges local branch into the checkout's branch, or with rebase
// replays the checkout's own commits onto it.
func Integrate(ctx context.Context, dir, branch string, rebase bool) (proto.OperationResult, error) {
	var none proto.OperationResult
	if err := startsOperation(ctx, dir); err != nil {
		return none, err
	}
	if err := localBranch(ctx, dir, branch); err != nil {
		return none, err
	}
	switch current := gitx.CurrentBranch(dir); current {
	case "":
		return none, coded(proto.CodeConflict, "check out a branch first: HEAD is detached")
	case branch:
		return none, coded(proto.CodeInvalid, "that is the branch checked out")
	}
	// Named in full: a tag of the same name would come before the branch.
	ref := "refs/heads/" + branch
	args := []string{"merge", "--no-edit", "--end-of-options", ref}
	if rebase {
		// rebase.autoStash would stash uncommitted work and put it back after,
		// under an agent that may be editing it, so it is refused instead.
		changed, err := gitx.ReadOnly(ctx, dir, "status", "--porcelain", "--untracked-files=no")
		if err != nil {
			return none, gitFailed(err)
		}
		if strings.TrimSpace(changed) != "" {
			return none, coded(proto.CodeConflict, "commit or stash the changes in this checkout before rebasing it")
		}
		args = withRebase([]string{"rebase", "--no-autostash", "--end-of-options", ref})
	}
	return mayConflict(ctx, dir, args...)
}

// maxTouched is the most files Touched names, so that switching between
// branches far apart does not copy the whole tree.
const maxTouched = 500

// Touched is the files of dir that a git operation may write over: those with
// changes first, then those that differ between the commits of span, given as
// git diff takes them ("A...B", or "A" and "B"). It is a best effort: what git
// cannot say is left out.
func Touched(ctx context.Context, dir string, span ...string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p != "" && !seen[p] && len(out) < maxTouched {
			seen[p] = true
			out = append(out, p)
		}
	}
	if st, err := Status(ctx, "", dir); err == nil {
		for _, c := range st.Changes {
			add(c.Path)
		}
	}
	if len(span) == 0 {
		return out
	}
	// reads no working tree: every caller passes commits.
	args := append([]string{"diff", "--name-only", "-z", "--no-renames", "--relative", "--no-ext-diff", "--no-textconv", "--end-of-options"}, span...)
	names, err := gitx.ReadOnlyCapped(ctx, dir, maxStatus, append(args, "--")...)
	if err != nil {
		return out
	}
	for p := range strings.SplitSeq(names, "\x00") {
		add(p)
	}
	return out
}
