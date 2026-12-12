package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// A worktree set is one new branch made in several repositories of a project
// folder, for a helper whose task spans them: a folder beside the project
// folder holding a linked worktree of each repository at the repository's own
// path, so that "api/main.go" names the same file in the set as in the
// project folder.

// SetMembers is the repositories, as paths in the project folder root, whose
// worktrees the folder dir holds when dir is a worktree set of root, and nil
// when it is not one. A set is beside root, is in no repository, and holds
// only linked worktrees, each of root's repository at the same path; a folder
// that also holds a repository or another worktree is not one. It is read
// without git.
func SetMembers(root, dir string) []string {
	root, dir = filepath.Clean(root), filepath.Clean(dir)
	if !filepath.IsAbs(dir) || !SameDir(filepath.Dir(dir), filepath.Dir(root)) || SameDir(dir, root) {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	members := LinkedWorktrees(dir)
	present := false
	for _, rel := range members {
		of, moved := worktreeOf(filepath.Join(dir, filepath.FromSlash(rel)), filepath.Join(root, filepath.FromSlash(rel)))
		if !of {
			return nil
		}
		present = present || !moved
	}
	// A repository may be renamed or deleted after its worktree is made, but
	// not every one.
	if !present {
		return nil
	}
	return members
}

// worktreeOf says whether the folder tree is a linked worktree of the
// repository at repo, as its .git file says: git writes there the folder it
// keeps for the worktree, inside the repository's .git/worktrees. moved says
// the repository is not there any more, renamed or deleted since, and the
// worktree still names where it was.
func worktreeOf(tree, repo string) (of, moved bool) {
	gitdir, ok := WorktreeGitDir(tree)
	if !ok {
		return false, false
	}
	kept := filepath.Dir(gitdir)
	if filepath.Base(kept) != "worktrees" {
		return false, false
	}
	own, err := os.Lstat(filepath.Join(repo, ".git"))
	if errors.Is(err, fs.ErrNotExist) {
		return namesFolder(filepath.Dir(kept), filepath.Join(repo, ".git")), true
	}
	return err == nil && own.IsDir() && SameDir(filepath.Dir(kept), filepath.Join(repo, ".git")), false
}

// WorktreeGitDir is the folder the .git file of the linked worktree tree
// names, where git keeps the worktree's record in its repository. git 2.48
// and later, with worktree.useRelativePaths, write it as a path from tree.
func WorktreeGitDir(tree string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(tree, ".git"))
	if err != nil {
		return "", false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir: ")
	if !ok || gitdir == "" {
		return "", false
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(tree, filepath.FromSlash(gitdir))
	}
	return filepath.Clean(gitdir), true
}

// namesFolder says whether path names the folder want, which need not be
// there: their last names match, case aside, up to a folder that is there and
// is the same in both.
func namesFolder(path, want string) bool {
	for {
		if SameDir(path, want) {
			return true
		}
		if !strings.EqualFold(filepath.Base(path), filepath.Base(want)) {
			return false
		}
		up, wantUp := filepath.Dir(path), filepath.Dir(want)
		if up == path || wantUp == want {
			return false
		}
		path, want = up, wantUp
	}
}
