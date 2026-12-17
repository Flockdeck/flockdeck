package vcs

// Local and remote-tracking branches: listing them, checking one out, and
// making, renaming and deleting local ones. Every name the client sends is
// checked before git sees it, and comes after --end-of-options.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// branchName refuses a name git cannot hold under kind ("refs/heads/" or
// "refs/remotes/"). check-ref-format does most of it; a leading dash would be
// read as a flag, and "@" alone or "HEAD" as HEAD, which it allows.
func branchName(ctx context.Context, dir, kind, name string) error {
	return checkRefName(ctx, dir, kind, name, "that is not a branch name")
}

// checkRefName is branchName for any kind of ref, refused with message.
func checkRefName(ctx context.Context, dir, kind, name, message string) error {
	bad := coded(proto.CodeInvalid, message)
	if name == "" || name == "@" || name == "HEAD" || name[0] == '-' {
		return bad
	}
	if _, err := gitx.ReadOnly(ctx, dir, "check-ref-format", kind+name); err != nil {
		// git that did not answer has not judged the name.
		if err := unanswered(err); err != nil {
			return err
		}
		return bad
	}
	return nil
}

// hasRef says whether ref is there. git that gave no answer (see
// gitx.Unanswered) is an error: no branch is not what it said.
func hasRef(ctx context.Context, dir, ref string) (bool, error) {
	_, err := gitx.ReadOnly(ctx, dir, "show-ref", "--verify", "--quiet", ref)
	if err != nil {
		return false, unanswered(err)
	}
	return true, nil
}

// localBranch checks that name is a local branch that is there.
func localBranch(ctx context.Context, dir, name string) error {
	if err := branchName(ctx, dir, "refs/heads/", name); err != nil {
		return err
	}
	if there, err := hasRef(ctx, dir, "refs/heads/"+name); err != nil {
		return err
	} else if !there {
		return coded(proto.CodeNotFound, "there is no branch "+name)
	}
	return nil
}

// newBranchName checks that name can be a new local branch, or the new name
// of branch moving when that is not "".
func newBranchName(ctx context.Context, dir, name, moving string) error {
	if err := branchName(ctx, dir, "refs/heads/", name); err != nil {
		return err
	}
	if there, err := hasRef(ctx, dir, "refs/heads/"+name); err != nil {
		return err
	} else if there {
		return coded(proto.CodeInvalid, "a branch with this name already exists")
	}
	other, err := branchInTheWay(ctx, dir, name, moving)
	if err != nil {
		return err
	}
	if other != "" {
		return coded(proto.CodeInvalid, "the branch "+other+" is in the way of "+name)
	}
	return nil
}

// branchInTheWay is a branch other than moving that git cannot keep name
// beside, or "" when there is none. git keeps a branch as a file, so a/b
// cannot be made beside a, nor a beside a/b. Asked first, a worktree set is
// refused before any of its worktrees is made, not part way through.
func branchInTheWay(ctx context.Context, dir, name, moving string) (string, error) {
	// A pattern lists the ref it names and those under it.
	patterns := []string{"refs/heads/" + name}
	for i := range len(name) {
		if name[i] == '/' {
			patterns = append(patterns, "refs/heads/"+name[:i])
		}
	}
	out, err := gitx.ReadOnly(ctx, dir, append([]string{"for-each-ref", "--format=%(refname)"}, patterns...)...)
	if err != nil {
		return "", gitFailed(err)
	}
	for _, ref := range outputLines(out) {
		other := strings.TrimPrefix(ref, "refs/heads/")
		if other != moving && (strings.HasPrefix(other, name+"/") || strings.HasPrefix(name, other+"/")) {
			return other, nil
		}
	}
	return "", nil
}

// commitOf is the full id of the commit ref names.
func commitOf(ctx context.Context, dir, ref string) (string, error) {
	if err := checkRev(ref); err != nil {
		return "", err
	}
	return resolveCommit(ctx, dir, ref)
}

// outputLines splits git's output into its non-empty lines.
func outputLines(out string) []string {
	var res []string
	for l := range strings.SplitSeq(out, "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			res = append(res, l)
		}
	}
	return res
}

// Refs lists the branches: local ones most recently used first, with whether
// HEAD holds all their commits, and the remote-tracking ones by name.
func Refs(ctx context.Context, dir string) (proto.RefList, error) {
	res := proto.RefList{Local: []proto.LocalBranch{}, Remote: []string{}, Tags: []proto.Tag{}}
	if _, err := repo(ctx, dir); err != nil {
		return res, err
	}
	all, err := gitx.Branches(dir)
	if err != nil {
		return res, gitFailed(err)
	}
	ups, err := gitx.Upstreams(dir)
	if err != nil {
		return res, gitFailed(err)
	}
	merged := map[string]bool{}
	// Before the first commit there is no HEAD to be merged into.
	if out, err := gitx.ReadOnly(ctx, dir, "for-each-ref", "--merged=HEAD", "--format=%(refname:lstrip=2)", "refs/heads/"); err == nil {
		for _, name := range outputLines(out) {
			merged[name] = true
		}
	}
	for _, b := range all {
		lb := proto.LocalBranch{Name: b.Name, Upstream: ups[b.Name], Merged: merged[b.Name]}
		// The branch checked out here is the one the list marks, not one in another worktree.
		if b.CheckedIn != "" && !b.Current {
			lb.Worktree = b.CheckedIn
		}
		res.Local = append(res.Local, lb)
	}
	out, err := gitx.ReadOnly(ctx, dir, "for-each-ref", "--format=%(refname:lstrip=2) %(symref)", "refs/remotes/")
	if err != nil {
		return res, gitFailed(err)
	}
	for _, l := range outputLines(out) {
		// origin/HEAD points at a branch, which is listed itself.
		if name, symref, _ := strings.Cut(l, " "); symref == "" {
			res.Remote = append(res.Remote, name)
		}
	}
	res.Current = currentOf(dir, all)
	res.Tags, res.MoreTags, err = tags(ctx, dir)
	return res, err
}

// writesFiles checks what every command that writes the working tree needs:
// a repository, and no setting of its own that makes git run a program as it
// compares, writes or merges files or signs a commit. It gives the
// checkout's prefix (see repo).
func writesFiles(ctx context.Context, dir string) (prefix string, err error) {
	prefix, err = repo(ctx, dir)
	if err != nil {
		return "", err
	}
	return prefix, gitFailed(gitx.UnsafeWriteConfig(ctx, dir))
}

// Switch checks out local branch name, or with remote the remote-tracking
// branch name, as a new local branch of the same name that tracks it. git
// carries changes in the working tree across, and refuses when one would be
// written over.
func Switch(ctx context.Context, dir, name string, remote bool) error {
	prefix, err := writesFiles(ctx, dir)
	if err != nil {
		return err
	}
	if !remote {
		if err := localBranch(ctx, dir, name); err != nil {
			return err
		}
		if other, err := checkedOutElsewhere(dir, name); err != nil || other != "" {
			if err != nil {
				return err
			}
			return coded(proto.CodeConflict, fmt.Sprintf("%s is checked out in the worktree %s, and a branch can be checked out in one place only. Open that worktree, or make a new branch from %s", name, filepath.Base(other), name))
		}
		if err := switchTargets(ctx, dir, prefix, "refs/heads/"+name); err != nil {
			return err
		}
		return gitFailed(gitx.WriteIndex(dir, "", "switch", "--no-guess", "--end-of-options", name))
	}
	if err := branchName(ctx, dir, "refs/remotes/", name); err != nil {
		return err
	}
	if there, err := hasRef(ctx, dir, "refs/remotes/"+name); err != nil {
		return err
	} else if !there {
		return coded(proto.CodeNotFound, "there is no remote branch "+name)
	}
	if err := switchTargets(ctx, dir, prefix, "refs/remotes/"+name); err != nil {
		return err
	}
	// Named in full: git refuses a bare name a tag also has, and the local
	// branch's name is still taken from the remote one's.
	return gitFailed(gitx.WriteIndex(dir, "", "switch", "--track", "--end-of-options", "refs/remotes/"+name))
}

// checkedOutElsewhere is the path of the worktree that has local branch name
// checked out, when that is not dir's own, or "".
func checkedOutElsewhere(dir, name string) (string, error) {
	all, err := gitx.Branches(dir)
	if err != nil {
		return "", gitFailed(err)
	}
	for _, b := range all {
		if b.Name == name && b.CheckedIn != "" && !b.Current {
			return b.CheckedIn, nil
		}
	}
	return "", nil
}

// CreateBranch makes local branch name at the commit from names, or at HEAD
// when from is empty, and with switchTo checks it out.
func CreateBranch(ctx context.Context, dir, name, from string, switchTo bool) error {
	if _, err := repo(ctx, dir); err != nil {
		return err
	}
	if err := newBranchName(ctx, dir, name, ""); err != nil {
		return err
	}
	start := "HEAD"
	if from != "" {
		id, err := commitOf(ctx, dir, from)
		if err != nil {
			return err
		}
		start = id
	}
	if !switchTo {
		return gitFailed(gitx.WriteIndex(dir, "", "branch", "--no-track", "--end-of-options", name, start))
	}
	prefix, err := writesFiles(ctx, dir)
	if err != nil {
		return err
	}
	if start != "HEAD" {
		if err := switchTargets(ctx, dir, prefix, start); err != nil {
			return err
		}
	}
	return gitFailed(gitx.WriteIndex(dir, "", "switch", "--no-track", "-c", name, "--end-of-options", start))
}

// RenameBranch renames local branch name to to.
func RenameBranch(ctx context.Context, dir, name, to string) error {
	if _, err := repo(ctx, dir); err != nil {
		return err
	}
	if err := localBranch(ctx, dir, name); err != nil {
		return err
	}
	if err := newBranchName(ctx, dir, to, name); err != nil {
		return err
	}
	return gitFailed(gitx.WriteIndex(dir, "", "branch", "--move", "--end-of-options", name, to))
}

// DeleteBranch deletes local branch name and says the commit it was at, the
// one way back to commits no other branch has. Without force, one whose
// commits git does not find merged is refused with a conflict, so that the
// user can be asked again. A branch that is checked out is refused either way.
func DeleteBranch(ctx context.Context, dir, name string, force bool) (proto.BranchDeleted, error) {
	var gone proto.BranchDeleted
	if _, err := repo(ctx, dir); err != nil {
		return gone, err
	}
	if err := localBranch(ctx, dir, name); err != nil {
		return gone, err
	}
	all, err := gitx.Branches(dir)
	if err != nil {
		return gone, gitFailed(err)
	}
	for _, b := range all {
		if b.Name == name && b.Current {
			return gone, coded(proto.CodeInvalid, name+" is checked out here; check out another branch first")
		}
		if b.Name == name && b.CheckedIn != "" {
			return gone, coded(proto.CodeInvalid, fmt.Sprintf("%s is checked out in the worktree %s; remove that worktree, or check out another branch there, first", name, filepath.Base(b.CheckedIn)))
		}
	}
	ref := "refs/heads/" + name
	if gone.Commit, err = line(ctx, dir, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}"); err != nil {
		return gone, err
	}
	if gone.Short, err = line(ctx, dir, "rev-parse", "--short", "--end-of-options", gone.Commit); err != nil {
		return gone, err
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	err = gitx.WriteIndex(dir, "", "branch", flag, "--end-of-options", name)
	if err != nil && !force {
		// Checked out was refused above, so what is left is git's merged check.
		refusal := &proto.Error{Code: proto.CodeConflict, Message: name + " has commits that are not merged"}
		if pe, ok := errors.AsType[*proto.Error](gitFailed(err)); ok {
			refusal.Detail = pe.Detail
		}
		return gone, refusal
	}
	return gone, gitFailed(err)
}
