package vcs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// NewWorktree makes a worktree beside the repository at dir on a new branch
// from its HEAD, and returns the worktree's folder.
func NewWorktree(ctx context.Context, dir, branch string) (string, error) {
	making.Lock()
	defer making.Unlock()
	// Refuses a folder that is not in a working tree, and asks where its top
	// and its shared git folder are in the same run of git.
	_, answers, err := repoAsking(ctx, dir, "--show-toplevel", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if len(answers) < 2 {
		return "", coded(proto.CodeGit, "git did not say where the repository is")
	}
	root, err := gitx.RootFrom(dir, answers[0])
	if err != nil {
		return "", gitFailed(err)
	}
	common, err := gitx.CommonDirFrom(dir, answers[1])
	if err != nil {
		return "", gitFailed(err)
	}
	if err := newBranchName(ctx, dir, branch, ""); err != nil {
		return "", err
	}
	path := gitx.DefaultWorktreePath(root, branch)
	if err := markPending(common, path); err != nil {
		return "", err
	}
	// Not deferred: a host stopped on the way must leave the record.
	stopAt("pending")
	if err := gitx.AddNewBranch(root, path, branch); err != nil {
		dropPending(common, path)
		return "", gitFailed(err)
	}
	stopAt("added")
	markMade(path)
	dropPending(common, path)
	return path, nil
}

// making is held while a worktree or a set is made, removed or discarded.
// Two sessions that ask for the same new branch at once, two managers
// starting helpers say, would both find the name free and both write its
// pending record; the one git then refused would take the other's record
// away while it was still being made. One at a time, the second is told the
// branch exists. Two devices that discard one worktree at once would both
// find it there and both start on it; the second is told it is gone.
var making sync.Mutex

// madeMark is the file Flockdeck leaves in the folder git keeps for a
// worktree Flockdeck made, inside the repository's .git/worktrees: outside
// the checkout, and gone with git's record of the worktree.
const madeMark = "flockdeck-made"

// markMade marks the worktree at path as Flockdeck's. Unmarked, it is only
// treated as one made by hand, whose work is never discarded, so a failure
// is let go.
func markMade(path string) {
	if dir, ok := gitx.GitDirFile(path); ok {
		_ = os.WriteFile(filepath.Join(dir, madeMark), nil, 0o600)
	}
}

// madeByFlockdeck says whether the worktree at path, which git lists, is one
// Flockdeck made: marked, or recorded as pending by a host stopped before
// it could mark it.
func madeByFlockdeck(path string) bool {
	dir, ok := gitx.GitDirFile(path)
	if !ok {
		return false
	}
	if _, err := os.Lstat(filepath.Join(dir, madeMark)); err == nil {
		return true
	}
	return madeWhilePending(path)
}

// SetMember is the worktree of repository repo, a path from the project
// folder, in the worktree set at set.
func SetMember(set, repo string) string {
	return filepath.Join(set, filepath.FromSlash(repo))
}

// MaxSetRepos is the most repositories a worktree set is made in.
const MaxSetRepos = proto.MaxSetRepos

// NewWorktreeSet makes a worktree set of the project folder root, as
// files.SetMembers describes one: a worktree on a new branch from HEAD in each
// repository repos names, in a new folder beside root, each at its
// repository's path. It returns the set's folder. The name is checked in every
// repository first, and a worktree that fails takes those made before it
// away, so a failure leaves nothing behind.
func NewWorktreeSet(ctx context.Context, root string, repos []string, branch string) (string, error) {
	making.Lock()
	defer making.Unlock()
	if len(repos) < 2 || len(repos) > MaxSetRepos {
		return "", coded(proto.CodeInvalid, fmt.Sprintf("a worktree set is made in 2 to %d repositories", MaxSetRepos))
	}
	dirs, commons := make([]string, len(repos)), make([]string, len(repos))
	for i, r := range repos {
		dir, err := files.RepoDir(root, r)
		if err != nil {
			return "", inRepo(r, err)
		}
		for j, d := range dirs[:i] {
			switch {
			case files.SameDir(d, dir):
				return "", coded(proto.CodeInvalid, r+" is named twice")
			// The inner one's worktree would be inside the outer one's,
			// where removing the outer one can delete it.
			case holds(d, dir):
				return "", coded(proto.CodeInvalid, r+" is inside "+repos[j])
			case holds(dir, d):
				return "", coded(proto.CodeInvalid, repos[j]+" is inside "+r)
			}
		}
		if err := newBranchName(ctx, dir, branch, ""); err != nil {
			return "", inRepo(r, err)
		}
		common, err := gitx.CommonDir(dir)
		if err != nil {
			return "", inRepo(r, gitFailed(err))
		}
		dirs[i], commons[i] = dir, common
	}
	set := gitx.DefaultWorktreePath(root, branch)
	member := func(i int) string { return SetMember(set, repos[i]) }
	for i := range dirs {
		if err := markPending(commons[i], member(i)); err != nil {
			dropPendings(commons[:i], member)
			return "", inRepo(repos[i], err)
		}
	}
	for i, dir := range dirs {
		if i > 0 {
			stopAt("member")
		}
		if err := gitx.AddNewBranch(dir, member(i), branch); err != nil {
			// Undone whatever happens to the call: a client that hangs up
			// now would leave the branches, and the name refused.
			undo := context.WithoutCancel(ctx)
			var left []string
			for j := range i {
				if undoMember(undo, dirs[j], member(j), branch) {
					left = append(left, member(j))
				}
				removeEmpty(set, member(j))
			}
			removeEmpty(set, member(i))
			dropPendings(commons, member)
			failed := inRepo(repos[i], gitFailed(err))
			if e, ok := errors.AsType[*proto.Error](failed); ok && len(left) > 0 {
				it := "it holds only the new checkout: delete it"
				if len(left) > 1 {
					it = "they hold only the new checkout: delete them"
				}
				e.Message += ". " + strings.Join(left, " and ") + " could not be removed, and " + it
			}
			return "", failed
		}
	}
	for i := range dirs {
		markMade(member(i))
	}
	dropPendings(commons, member)
	return set, nil
}

// dropPendings drops the pending record of each member of a set, of the
// repository whose shared git folder is commons[i]. Not deferred: a host
// stopped on the way must leave them.
func dropPendings(commons []string, member func(int) string) {
	for i, common := range commons {
		dropPending(common, member(i))
	}
}

// undoMember takes away a worktree of a set being made, at path, of the
// repository at dir, with its new branch, and says whether its folder is
// left. A folder that cannot be removed, a file held open in it, keeps git's
// record of the worktree, which keeps its branch checked out; the record
// goes too, so that the branch goes and the name can be used again. The
// folder holds nothing but the checkout just made.
func undoMember(ctx context.Context, dir, path, branch string) (left bool) {
	if err := removeMember(dir, path); err != nil {
		_ = removeFolder(path)
		if _, err := os.Lstat(path); err == nil {
			forgetWorktree(dir, path)
		}
		_, _ = gitx.Prune(dir)
	}
	_, _ = DeleteBranch(ctx, dir, branch, true)
	_, err := os.Lstat(path)
	return err == nil
}

// forgetWorktree removes git's record of the linked worktree at path from
// the repository at dir: the folder its .git file names, when that is one of
// the repository's own.
func forgetWorktree(dir, path string) {
	gitdir, ok := files.WorktreeGitDir(path)
	if !ok {
		return
	}
	common, err := gitx.CommonDir(dir)
	if err != nil || !files.SameDir(filepath.Dir(gitdir), filepath.Join(common, "worktrees")) {
		return
	}
	_ = os.RemoveAll(gitdir)
}

// removeMember and removeFolder remove a worktree of a set and a folder, as
// variables so that a test can have them fail as a file held open makes them.
var (
	removeMember = removeSetMember
	removeFolder = os.RemoveAll
)

// removeSetMember removes the worktree at path of the repository at dir,
// with whatever is in it.
func removeSetMember(dir, path string) error { return gitx.Remove(dir, path, true) }

// holds reports whether the repository folder inner is inside outer. Both
// come from RepoDir with one root, which reaches them through no link, so
// their names compare as they are: resolving one alone would set a root
// named another way, such as an 8.3 name or macOS's /var, apart from the
// other.
func holds(outer, inner string) bool {
	rel, err := filepath.Rel(outer, inner)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// inRepo names the repository of a set that an error came from.
func inRepo(repo string, err error) error {
	if e, ok := errors.AsType[*proto.Error](err); ok {
		c := *e
		c.Message = repo + ": " + e.Message
		return &c
	}
	return err
}

// SetHolding is the worktree set of the project folder root that holds the
// worktree at path, or "" when no set does.
func SetHolding(root, path string) string {
	parent := filepath.Dir(filepath.Clean(root))
	for d := filepath.Dir(filepath.Clean(path)); ; d = filepath.Dir(d) {
		up := filepath.Dir(d)
		if up == d {
			return ""
		}
		if files.SameDir(up, parent) {
			if files.SetMembers(root, d) != nil {
				return d
			}
			return ""
		}
	}
}

// removeEmpty removes path and the folders above it up to set, set included,
// while each is empty.
func removeEmpty(set, path string) {
	for d := filepath.Clean(path); ; d = filepath.Dir(d) {
		rel, err := filepath.Rel(set, d)
		if err != nil || rel != "." && !filepath.IsLocal(rel) {
			return
		}
		if err := os.Remove(d); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return
		}
		if rel == "." {
			return
		}
	}
}
