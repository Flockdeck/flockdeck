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
// that needs it, drop.
func stashRef(ctx context.Context, dir, id string) (string, error) {
	list, err := Stashes(ctx, dir)
	if err != nil {
		return "", err
	}
	for i, s := range list.Stashes {
		if s.ID == id && id != "" {
			return "stash@{" + strconv.Itoa(i) + "}", nil
		}
	}
	return "", coded(proto.CodeNotFound, "that stash is not there any more")
}

// Stash puts the changes under the checkout aside, and with untracked its
// untracked files too, leaving it as the last commit has it.
func Stash(ctx context.Context, dir, message string, untracked bool) error {
	if err := writesFiles(ctx, dir); err != nil {
		return err
	}
	if err := idle(ctx, dir); err != nil {
		return err
	}
	if strings.ContainsFunc(message, func(r rune) bool { return r < ' ' }) {
		return coded(proto.CodeInvalid, "a stash message is one line")
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return err
	}
	some := false
	for _, c := range st.Changes {
		some = some || untracked || c.Index != "?"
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
	return gitFailed(gitx.WriteIndex(dir, "", append(args, "--", ".")...))
}

// Unstash applies stash id to the working tree. Unless keep is set it is
// dropped, but only when it applied without conflicts.
func Unstash(ctx context.Context, dir, id string, keep bool) (proto.OperationResult, error) {
	var none proto.OperationResult
	if err := writesFiles(ctx, dir); err != nil {
		return none, err
	}
	if err := idle(ctx, dir); err != nil {
		return none, err
	}
	// Checked against the list, and then applied by id, which a stash made
	// meanwhile does not move.
	if _, err := stashRef(ctx, dir, id); err != nil {
		return none, err
	}
	res, err := stopped(ctx, dir, gitx.WriteIndex(dir, "", "stash", "apply", id))
	if err != nil || keep || len(res.Conflicts) > 0 {
		return res, err
	}
	return res, DropStash(ctx, dir, id)
}

// DropStash deletes stash id.
func DropStash(ctx context.Context, dir, id string) error {
	ref, err := stashRef(ctx, dir, id)
	if err != nil {
		return err
	}
	return gitFailed(gitx.WriteIndex(dir, "", "stash", "drop", ref))
}
