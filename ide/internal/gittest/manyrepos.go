package gittest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// ManyRepos is the size of the folder of repositories ManyReposFolder makes.
const (
	ManyRepos      = 30 // repositories in the folder
	ManyLarge      = 5  // r00 to r04 have ManyLargeFiles files each
	ManyLargeFiles = 3000
	ManySmallFiles = 40
	// ManyWorktrees of the large and small repositories have a linked
	// worktree beside them, named after the repository with "-wt".
	ManyWorktrees = 3
	// ManyModules repositories, r05 on, have an ignored node_modules of
	// ManyModuleFiles files.
	ManyModules     = 6
	ManyModuleFiles = 2000
	// ManyBranches is how many loose branches each repository has.
	ManyBranches = 20
)

// manyVersion names the folder on disk: change it when the folder's shape
// changes, so a folder made by an older version is not used.
const manyVersion = "v1"

var (
	manyOnce sync.Once
	manyRoot string
	manyErr  error
)

// ManyReposFolder is a project folder of ManyRepos repositories, as a person
// who keeps every clone of their work in one folder has: r00 to r23 at the top,
// r24 to r29 two folders down in group/team, each on main and tracking
// origin/main. See the constants for which are large, which have a worktree and
// which have node_modules. A few notes sit outside them all.
//
// It takes a minute or so to make, so it is made once, in the temporary folder,
// and kept for the next run; a benchmark that changes a file puts it back.
// Remove the flockdeck-manyrepos-* folder of the temporary folder to free it.
// Only benchmarks use it.
func ManyReposFolder(tb testing.TB) string {
	tb.Helper()
	manyOnce.Do(func() {
		manyRoot = filepath.Join(os.TempDir(), "flockdeck-manyrepos-"+manyVersion)
		if _, err := os.Stat(filepath.Join(manyRoot, ".ready")); err == nil {
			return
		}
		if err := os.RemoveAll(manyRoot); err != nil {
			manyErr = err
			return
		}
		manyErr = makeManyRepos(tb, manyRoot)
	})
	if manyErr != nil {
		tb.Fatal(manyErr)
	}
	return manyRoot
}

// ManyRepoPath is the path of repository i of ManyReposFolder in the folder.
func ManyRepoPath(i int) string {
	if i >= 24 {
		return fmt.Sprintf("group/team/r%02d", i)
	}
	return fmt.Sprintf("r%02d", i)
}

// ManyLargeFile is a tracked file of large repository r00, relative to it.
const ManyLargeFile = "pkg030/file025.go"

func makeManyRepos(tb testing.TB, root string) error {
	put := func(path, text string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(text), 0o600)
	}
	tree := func(dir string, n int, ext string) error {
		for f := range n {
			name := filepath.Join(dir, fmt.Sprintf("pkg%03d", f/50), fmt.Sprintf("file%03d%s", f%50, ext))
			if err := put(name, fmt.Sprintf("package pkg%03d\n\n// File %d.\nvar V%d = %d\n", f/50, f, f, f)); err != nil {
				return err
			}
		}
		return nil
	}
	for i := range ManyRepos {
		dir := filepath.Join(root, filepath.FromSlash(ManyRepoPath(i)))
		n := ManySmallFiles
		if i < ManyLarge {
			n = ManyLargeFiles
		}
		if err := tree(dir, n, ".go"); err != nil {
			return err
		}
		if err := put(filepath.Join(dir, ".gitignore"), "node_modules/\nout/\n"); err != nil {
			return err
		}
		Run(tb, dir, "init", "-q", "--initial-branch=main")
		for _, kv := range [][2]string{{"core.autocrlf", "false"}, {"user.name", "t"}, {"user.email", "t@example.com"},
			{"remote.origin.url", filepath.Join(root, "nowhere.git")}, {"remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"},
			{"branch.main.remote", "origin"}, {"branch.main.merge", "refs/heads/main"}} {
			Run(tb, dir, "config", kv[0], kv[1])
		}
		Run(tb, dir, "add", "-A")
		Run(tb, dir, "commit", "-q", "-m", "first")
		Run(tb, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
		for b := range ManyBranches {
			Run(tb, dir, "branch", fmt.Sprintf("topic/b%02d", b))
		}
		if i >= ManyLarge && i < ManyLarge+ManyModules {
			if err := tree(filepath.Join(dir, "node_modules"), ManyModuleFiles, ".js"); err != nil {
				return err
			}
		}
	}
	// A worktree of the first large repository and of two small ones.
	for _, i := range []int{0, ManyLarge + ManyModules, ManyLarge + ManyModules + 1}[:ManyWorktrees] {
		dir := filepath.Join(root, filepath.FromSlash(ManyRepoPath(i)))
		Run(tb, dir, "worktree", "add", "-q", "-b", "session", dir+"-wt")
	}
	for i := range 20 {
		if err := put(filepath.Join(root, "notes", fmt.Sprintf("n%02d.md", i)), strings.Repeat("notes\n", 10)); err != nil {
			return err
		}
	}
	return put(filepath.Join(root, ".ready"), manyVersion+"\n")
}
