package files

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// RepoPart is one repository's share of paths in a project folder that is
// not a repository itself: Repo is its path in the folder, empty for paths in
// no repository, and Rels are the paths relative to it.
type RepoPart struct {
	Repo string
	Rels []string
}

// SplitByRepo sorts paths relative to the folder root by the repository
// inside root that holds each: the nearest folder above it with a .git
// folder of its own, and not inside another repository. Each part keeps the
// order its paths came in.
func SplitByRepo(root string, rels []string) []RepoPart {
	return splitBy(root, rels, func(fi os.FileInfo) bool { return fi.IsDir() })
}

// SplitByCheckout is SplitByRepo with every working tree inside root taken
// as one of its own, as git takes it: a linked worktree, whose .git is a
// file, as well as a repository. A worktree made beside a repository of the
// folder is inside the folder, and git answers for its files only there.
func SplitByCheckout(root string, rels []string) []RepoPart {
	return splitBy(root, rels, func(os.FileInfo) bool { return true })
}

// splitBy is SplitByRepo where a folder is the top of a checkout when counts
// takes the .git it holds.
func splitBy(root string, rels []string, counts func(git os.FileInfo) bool) []RepoPart {
	repoOf := map[string]string{} // folder to the repository holding it
	var holder func(dir string) string
	holder = func(dir string) string {
		if dir == "." || dir == "" {
			return ""
		}
		if r, ok := repoOf[dir]; ok {
			return r
		}
		r := holder(path.Dir(dir))
		if r == "" {
			if fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(dir), ".git")); err == nil && counts(fi) {
				r = dir
			}
		}
		repoOf[dir] = r
		return r
	}
	var parts []RepoPart
	index := map[string]int{}
	for _, rel := range rels {
		repo := holder(path.Dir(rel))
		i, ok := index[repo]
		if !ok {
			i = len(parts)
			index[repo] = i
			parts = append(parts, RepoPart{Repo: repo})
		}
		if repo != "" {
			rel = strings.TrimPrefix(rel, repo+"/")
		}
		parts[i].Rels = append(parts[i].Rels, rel)
	}
	return parts
}

const (
	// repoDepth is how many folders below the project folder a repository
	// is looked for: repos/flockdeck, and repos/clients/acme/web.
	repoDepth = 3
	// maxRepos bounds the repositories found in one project folder.
	maxRepos = 200
	// maxRepoDirs bounds the folders read looking for them.
	maxRepoDirs = 5000
)

// notRepoFolders are folders never looked in for a repository: packages, build
// output and the folders tools keep for themselves.
var notRepoFolders = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"bin": true, "obj": true, "out": true, "__pycache__": true, "venv": true,
}

// Repos finds the git repositories in the project folder root. A root that
// is in a repository has that one only, as Path "". Otherwise each folder up
// to repoDepth below it with a .git folder of its own is one, and is not
// looked inside: a nested clone, a linked worktree (its .git is a file) and
// a submodule are left to the repository that holds them. Hidden folders and
// those in notRepoFolders are passed over.
func Repos(root string) []proto.Repo { return ReposUntil(context.Background(), root) }

// ReposUntil is Repos, given up when ctx ends: git is stopped and the walk
// ends, with what was found by then.
func ReposUntil(ctx context.Context, root string) []proto.Repo {
	// git is asked only when a folder on the way up has a .git: starting it
	// costs more than the whole walk below.
	if gitAbove(root) && gitx.IsRepoUntil(ctx, root) {
		return []proto.Repo{{Path: "", Branch: HeadBranch(root)}}
	}
	own, _ := checkoutsIn(ctx, root)
	found := make([]proto.Repo, len(own))
	for i, rel := range own {
		found[i] = proto.Repo{Path: rel, Branch: HeadBranch(filepath.Join(root, filepath.FromSlash(rel)))}
	}
	return found
}

// LinkedWorktrees is the linked worktrees in the folder dir, found as Repos
// finds repositories, as paths in dir, when dir holds no repository: a
// worktree set's.
func LinkedWorktrees(dir string) []string {
	own, linked := checkoutsIn(context.Background(), dir)
	if len(own) > 0 {
		return nil
	}
	return linked
}

// checkoutsIn finds the checkouts in the folder root, as Repos describes,
// each a path in root, sorted: own are those whose .git is a folder,
// repositories, and linked those whose .git is a file, linked worktrees and
// submodules. Neither is looked inside.
func checkoutsIn(ctx context.Context, root string) (own, linked []string) {
	read := 0
	var walk func(dir, rel string, depth int)
	walk = func(dir, rel string, depth int) {
		if depth > repoDepth || len(own) >= maxRepos || read >= maxRepoDirs || ctx.Err() != nil {
			return
		}
		read++
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			// A link or junction is not followed out of the project folder.
			if e.Type() != os.ModeDir || strings.HasPrefix(name, ".") || notRepoFolders[strings.ToLower(name)] {
				continue
			}
			sub, subRel := filepath.Join(dir, name), name
			if rel != "" {
				subRel = rel + "/" + name
			}
			if fi, err := os.Lstat(filepath.Join(sub, ".git")); err == nil {
				switch {
				case !fi.IsDir():
					linked = append(linked, subRel)
				case len(own) < maxRepos:
					own = append(own, subRel)
				}
				continue
			}
			walk(sub, subRel, depth+1)
		}
	}
	walk(root, "", 1)
	slices.Sort(own)
	slices.Sort(linked)
	return own, linked
}

// HeadBranch is the branch checked out in the working tree that holds dir,
// read from its HEAD file rather than by running git; empty when detached
// or unreadable. The tree's .git is the nearest above dir: a folder, or in a
// linked worktree a file naming git's folder for it.
func HeadBranch(dir string) string {
	gitDir, ok := gitDirOf(dir)
	if !ok {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: refs/heads/")
	if !ok {
		return ""
	}
	// A repository that keeps its refs in reftable has the placeholder
	// ".invalid" here, and only git can say its branch.
	if ref == ".invalid" {
		return gitx.CurrentBranch(dir)
	}
	return ref
}

// gitDirOf is git's folder for the working tree that holds dir.
func gitDirOf(dir string) (string, bool) {
	for {
		dotGit := filepath.Join(dir, ".git")
		if fi, err := os.Lstat(dotGit); err == nil {
			if fi.IsDir() {
				return dotGit, true
			}
			b, err := os.ReadFile(dotGit)
			if err != nil {
				return "", false
			}
			to, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
			if !ok {
				return "", false
			}
			if !filepath.IsAbs(to) {
				to = filepath.Join(dir, to)
			}
			return filepath.Clean(to), true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

// gitAbove says whether dir or a folder above it has a .git folder or file,
// as any repository that holds dir has.
func gitAbove(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}
