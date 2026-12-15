package vcs

// The stash: changes put aside and brought back. A stash is named by its commit
// id, which stays the same while its place in the list moves.

import (
	"context"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// maxStashes is the most stashes listed.
const maxStashes = 200

// Stashes lists the stashes, newest first.
func Stashes(ctx context.Context, dir string) (proto.StashList, error) {
	res := proto.StashList{Stashes: []proto.Stash{}}
	if _, err := repo(ctx, dir); err != nil {
		return res, err
	}
	out, err := gitx.ReadOnly(ctx, dir, "stash", "list", "--no-show-signature", "-z", "-n", strconv.Itoa(maxStashes), "--format=%H%x1f%gs%x1f%aI")
	if err != nil {
		return res, gitFailed(err)
	}
	for rec := range strings.SplitSeq(out, "\x00") {
		f := strings.Split(strings.TrimLeft(rec, "\n"), "\x1f")
		if len(f) == 3 {
			res.Stashes = append(res.Stashes, proto.Stash{ID: f[0], Message: f[1], Date: f[2]})
		}
	}
	return res, nil
}

// stashRef is how git names the stash with commit id, stash@{n}, which holds
// only until the list changes: it is asked for straight before the one command
// that needs it, drop. The stash is returned beside it.
func stashRef(ctx context.Context, dir, id string) (string, proto.Stash, error) {
	list, err := Stashes(ctx, dir)
	if err != nil {
		return "", proto.Stash{}, err
	}
	for i, s := range list.Stashes {
		if s.ID == id && id != "" {
			return "stash@{" + strconv.Itoa(i) + "}", s, nil
		}
	}
	return "", proto.Stash{}, coded(proto.CodeNotFound, "that stash is not there any more")
}

// Stash puts the changes under the checkout aside, and with untracked its
// untracked files too, leaving it as the last commit has it. With paths, only
// the changes to those files are put aside.
func Stash(ctx context.Context, dir, message string, untracked bool, paths []string) error {
	if _, err := startsOperation(ctx, dir); err != nil {
		return err
	}
	if strings.ContainsFunc(message, func(r rune) bool { return r < ' ' }) {
		return coded(proto.CodeInvalid, "a stash message is one line")
	}
	if len(paths) > proto.MaxStashPaths {
		return coded(proto.CodeTooLarge, "a stash names at most "+strconv.Itoa(proto.MaxStashPaths)+" files")
	}
	picked := map[string]bool{}
	for _, p := range paths {
		if err := visible(dir, p); err != nil {
			return err
		}
		picked[p] = true
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return err
	}
	some := false
	for _, c := range st.Changes {
		if len(picked) == 0 || picked[c.Path] {
			some = some || untracked || c.Index != "?"
		}
	}
	// git says so and succeeds, which would read as a stash made.
	if !some {
		return coded(proto.CodeConflict, "there are no changes to stash")
	}
	args := []string{"stash", "push"}
	if untracked {
		args = append(args, "--include-untracked")
	}
	if message != "" {
		args = append(args, "--message", message)
	}
	// "." is the checkout, which may be a subfolder of its repository.
	specs := []string{"."}
	if len(paths) > 0 {
		specs = nil
		for _, p := range paths {
			specs = append(specs, literal(p))
		}
	}
	return gitFailed(gitx.WriteIndex(dir, "", append(append(args, "--"), specs...)...))
}

// StashBranch makes branch name at the commit stash id was made on, checks it
// out, and applies the stash there, which then cannot conflict with later
// commits. The stash is dropped once it applies.
func StashBranch(ctx context.Context, dir, id, name string) (proto.OperationResult, error) {
	var none proto.OperationResult
	if _, err := startsOperation(ctx, dir); err != nil {
		return none, err
	}
	if err := branchName(ctx, dir, "refs/heads/", name); err != nil {
		return none, err
	}
	// git drops the stash afterwards, which it can only do by its place in
	// the list, asked for straight before; the name cannot start with "-".
	ref, _, err := stashRef(ctx, dir, id)
	if err != nil {
		return none, err
	}
	return mayConflict(ctx, dir, "stash", "branch", name, ref)
}

// Unstash applies stash id to the working tree. Unless keep is set it is
// dropped, but only when it applied without conflicts.
func Unstash(ctx context.Context, dir, id string, keep bool) (proto.OperationResult, error) {
	var none proto.OperationResult
	if _, err := startsOperation(ctx, dir); err != nil {
		return none, err
	}
	// Checked against the list, and then applied by id, which a stash made
	// meanwhile does not move.
	if _, _, err := stashRef(ctx, dir, id); err != nil {
		return none, err
	}
	res, err := mayConflict(ctx, dir, "stash", "apply", id)
	if err != nil || keep || len(res.Conflicts) > 0 {
		return res, err
	}
	_, err = DropStash(ctx, dir, id)
	return res, err
}

// DropStash deletes stash id, and says what RestoreStash needs to put it back:
// its commit, which git keeps until it prunes what nothing reaches, and the
// line the stash list shows for it.
func DropStash(ctx context.Context, dir, id string) (proto.StashDropped, error) {
	ref, s, err := stashRef(ctx, dir, id)
	if err != nil {
		return proto.StashDropped{}, err
	}
	return proto.StashDropped{Commit: s.ID, Message: s.Message}, gitFailed(gitx.WriteIndex(dir, "", "stash", "drop", ref))
}

// RestoreStash puts a dropped stash back on the list, newest, with message as
// its line. commit must be a stash git still has that is not on the list.
func RestoreStash(ctx context.Context, dir, commit, message string) error {
	if _, err := repo(ctx, dir); err != nil {
		return err
	}
	if !fullID.MatchString(commit) {
		return coded(proto.CodeInvalid, "a stash is named by its full commit id")
	}
	if strings.ContainsFunc(message, func(r rune) bool { return r < ' ' }) {
		return coded(proto.CodeInvalid, "a stash message is one line")
	}
	if _, err := resolveCommit(ctx, dir, commit); err != nil {
		return coded(proto.CodeNotFound, "git no longer has that stash")
	}
	// A stash is a commit with the HEAD it was made on and its index as parents.
	out, err := gitx.ReadOnly(ctx, dir, "rev-list", "--parents", "-n", "1", "--end-of-options", commit)
	if err != nil {
		return gitFailed(err)
	}
	if len(strings.Fields(out)) < 3 {
		return coded(proto.CodeInvalid, "that commit is not a stash")
	}
	list, err := Stashes(ctx, dir)
	if err != nil {
		return err
	}
	for _, s := range list.Stashes {
		if s.ID == commit {
			return coded(proto.CodeConflict, "that stash is on the list already")
		}
	}
	return gitFailed(gitx.WriteIndex(dir, "", "stash", "store", "-m", message, commit))
}
