package gitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// GitDirFile is the folder the .git file of tree names: a linked worktree's
// record in its repository, or a submodule's repository. git 2.48 and later,
// with worktree.useRelativePaths, write it as a path from tree.
func GitDirFile(tree string) (string, bool) {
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

// CommonDirAt is commonDirAt, for a caller outside gitx.
func CommonDirAt(tree string) (string, bool) { return commonDirAt(tree) }

// commonDirAt is where the repository whose working tree has its top at tree
// keeps its refs, read from its files: false when tree has no .git there.
func commonDirAt(tree string) (string, bool) {
	gitdir := filepath.Join(tree, ".git")
	fi, err := os.Lstat(gitdir)
	if err != nil {
		return "", false
	}
	if !fi.IsDir() {
		var ok bool
		if gitdir, ok = GitDirFile(tree); !ok {
			return "", false
		}
	}
	data, err := os.ReadFile(filepath.Join(gitdir, "commondir"))
	if errors.Is(err, fs.ErrNotExist) {
		return gitdir, true
	}
	if err != nil {
		return "", false
	}
	common := filepath.FromSlash(strings.TrimSpace(string(data)))
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitdir, common)
	}
	return filepath.Clean(common), true
}

// HasRef says whether ref, a full name such as refs/remotes/origin/main, is
// in the repository whose working tree has its top at tree, read from the
// repository's files rather than by starting git, which costs about 40 ms on
// Windows. known is false when the files cannot say: tree is not the top of a
// working tree, the repository keeps its refs in reftable, or ref is not a
// name git writes.
func HasRef(tree, ref string) (has, known bool) {
	if !strings.HasPrefix(ref, "refs/") || strings.Contains(ref, "..") || strings.ContainsAny(ref, "\\\x00") {
		return false, false
	}
	common, ok := commonDirAt(tree)
	if !ok {
		return false, false
	}
	if _, err := os.Lstat(filepath.Join(common, "reftable")); err == nil {
		return false, false
	}
	// A loose ref is a file; a folder of that name holds others, and the ref
	// itself can then only be packed.
	switch fi, err := os.Lstat(filepath.Join(common, filepath.FromSlash(ref))); {
	case err == nil && fi.Mode().IsRegular():
		return true, true
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return false, false
	}
	packed, err := os.ReadFile(filepath.Join(common, "packed-refs"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, true
	}
	if err != nil {
		return false, false
	}
	for line := range strings.SplitSeq(string(packed), "\n") {
		id, name, ok := strings.Cut(strings.TrimRight(line, "\r"), " ")
		if ok && name == ref && id != "" && id[0] != '#' && id[0] != '^' {
			return true, true
		}
	}
	return false, true
}
