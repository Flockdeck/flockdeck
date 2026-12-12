package vcs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// NewWorktree makes a worktree beside the repository at dir on a new branch
// from its HEAD, and returns the worktree's folder.
func NewWorktree(ctx context.Context, dir, branch string) (string, error) {
	// Refuses a folder that is not in a working tree.
	if _, err := repo(ctx, dir); err != nil {
		return "", err
	}
	if err := newBranchName(ctx, dir, branch, ""); err != nil {
		return "", err
	}
	root, err := gitx.Root(dir)
	if err != nil {
		return "", gitFailed(err)
	}
	path := gitx.DefaultWorktreePath(root, branch)
	if err := gitx.AddNewBranch(root, path, branch); err != nil {
		return "", gitFailed(err)
	}
	return path, nil
}

// MaxSetRepos is the most repositories a worktree set is made in.
const MaxSetRepos = 8

// NewWorktreeSet makes a worktree set of the project folder root, as
// files.SetMembers describes one: a worktree on a new branch from HEAD in each
// repository repos names, in a new folder beside root, each at its
// repository's path. It returns the set's folder. The name is checked in every
// repository first, and a worktree that fails takes those made before it
// away, so a failure leaves nothing behind.
func NewWorktreeSet(ctx context.Context, root string, repos []string, branch string) (string, error) {
	if len(repos) < 2 || len(repos) > MaxSetRepos {
		return "", coded(proto.CodeInvalid, fmt.Sprintf("a worktree set is made in 2 to %d repositories", MaxSetRepos))
	}
	dirs := make([]string, len(repos))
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
		dirs[i] = dir
	}
	set := gitx.DefaultWorktreePath(root, branch)
	member := func(i int) string { return filepath.Join(set, filepath.FromSlash(repos[i])) }
	for i, dir := range dirs {
		if err := gitx.AddNewBranch(dir, member(i), branch); err != nil {
			for j := range i {
				_ = gitx.Remove(dirs[j], member(j), true)
				_, _ = DeleteBranch(ctx, dirs[j], branch, true)
				removeEmpty(set, member(j))
			}
			removeEmpty(set, member(i))
			return "", inRepo(repos[i], gitFailed(err))
		}
	}
	return set, nil
}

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
