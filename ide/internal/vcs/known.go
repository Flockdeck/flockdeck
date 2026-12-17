package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// knownRepos remembers the folders git said were in a working tree, so that
// repo, which nearly every call makes first, starts git once for a folder
// rather than every time: a run of git costs 50 to 100 ms on Windows.
//
// Only a yes is kept, and only while the folder and the .git of its working
// tree are the same ones, with no .git between them: a folder removed or
// replaced, a repository removed, and a repository made inside the working
// tree are all asked of git again. A repository made again in its place may
// be taken for the old one where the system reuses the .git's inode, as
// Linux does, but its answer is the same. A folder in .git, in a bare
// repository, or in none, is never kept, and asks git every time as before.
type knownRepos struct {
	mu sync.Mutex
	m  map[string]knownRepo
}

// knownRepo is what repo found of a folder: its prefix in the working tree,
// and the folder and the tree's .git as they were.
type knownRepo struct {
	prefix  string
	top     string
	dir     os.FileInfo
	dotGit  os.FileInfo
	between []string // the folders from dir up to top, top left out
}

// maxKnownRepos bounds the folders remembered. A host opens a few projects,
// each asked about at a few folders; once full, the lot is forgotten.
const maxKnownRepos = 512

var known = &knownRepos{m: map[string]knownRepo{}}

// get gives the prefix of dir if it is remembered and still the same.
func (k *knownRepos) get(dir string) (string, bool) {
	k.mu.Lock()
	r, ok := k.m[dir]
	k.mu.Unlock()
	if !ok {
		return "", false
	}
	if !stillIs(os.Stat, dir, r.dir) || !stillIs(os.Lstat, filepath.Join(r.top, ".git"), r.dotGit) || gitBetween(r.between) {
		k.mu.Lock()
		delete(k.m, dir)
		k.mu.Unlock()
		return "", false
	}
	return r.prefix, true
}

// put remembers dir, which git says is at prefix in its working tree: the
// top is a folder up for each part of prefix. A top with no .git, as when the
// way up from dir goes through a link, is not remembered.
func (k *knownRepos) put(dir, prefix string) {
	top := filepath.Clean(dir)
	var between []string
	for range strings.Count(prefix, "/") {
		between = append(between, top)
		top = filepath.Dir(top)
	}
	d, err := os.Stat(dir)
	if err != nil {
		return
	}
	g, err := os.Lstat(filepath.Join(top, ".git"))
	if err != nil || gitBetween(between) {
		return
	}
	// On Windows a stat may leave the file's identity to be read when it is
	// first compared, from the path as it is then: compared now, it is read
	// from the folder and the .git that are there now.
	os.SameFile(d, d)
	os.SameFile(g, g)
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.m) >= maxKnownRepos {
		clear(k.m)
	}
	k.m[dir] = knownRepo{prefix: prefix, top: top, dir: d, dotGit: g, between: between}
}

// stillIs says whether path, read with stat, is still the file was is.
func stillIs(stat func(string) (os.FileInfo, error), path string, was os.FileInfo) bool {
	now, err := stat(path)
	return err == nil && os.SameFile(now, was)
}

// gitBetween says whether any of folders has a .git of its own: a working
// tree, or a repository made inside the remembered one.
func gitBetween(folders []string) bool {
	for _, f := range folders {
		if _, err := os.Lstat(filepath.Join(f, ".git")); err == nil {
			return true
		}
	}
	return false
}
