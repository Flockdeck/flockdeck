package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ErrFarGitDir is the refusal of a working tree whose .git file sends git to
// another machine.
var ErrFarGitDir = errors.New("this folder's .git file points to a network location, so Flockdeck does not run git here")

// farGitDir refuses dir when the repository git finds from it keeps its files
// on another machine while dir does not: a .git file can name a network share,
// and git on Windows connects to it, signed in as the user, to read it. The
// commondir file of the folder it names is followed the same way. A working
// tree on a share whose repository is on that same share is left alone.
func farGitDir(dir string) error {
	tree, ok := gitFileAbove(dir)
	if !ok {
		return nil
	}
	gitdir, ok := GitDirFile(tree)
	if !ok {
		return nil
	}
	if far(tree, gitdir) {
		return ErrFarGitDir
	}
	data, err := os.ReadFile(filepath.Join(gitdir, "commondir"))
	if err != nil {
		return nil
	}
	common := filepath.FromSlash(strings.TrimSpace(string(data)))
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitdir, common)
	}
	if far(tree, common) {
		return ErrFarGitDir
	}
	return nil
}

// gitFileAbove is the nearest folder at or above dir that has a .git entry,
// when that entry is a file.
func gitFileAbove(dir string) (string, bool) {
	at, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	for {
		if fi, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			return at, !fi.IsDir()
		}
		up := filepath.Dir(at)
		if up == at {
			return "", false
		}
		at = up
	}
}

// far reports whether path is on another machine and on another volume than
// tree.
func far(tree, path string) bool {
	return onAnotherMachine(path) && !strings.EqualFold(filepath.VolumeName(tree), filepath.VolumeName(path))
}
