package spawn

// What a helper in a worktree set changed: each repository's worktree is read
// on its own, and what it gives is named by the repository.

import (
	"maps"
	"path/filepath"
	"slices"
)

// maxEach is the most commits or files a helper's result lists.
const maxEach = 200

// setChanges is Changes and Made for a helper in the worktree set at set,
// whose worktree of each repository started at bases[repo]. Files are named
// by their path in the set, as in the project folder, and commits by their
// repository first; the branch is the one each worktree is on.
func (t *Team) setChanges(set string, bases map[string]string) (branch string, commits, files, made []string) {
	commits, files = []string{}, []string{}
	for _, repo := range slices.Sorted(maps.Keys(bases)) {
		dir := filepath.Join(set, filepath.FromSlash(repo))
		b, c, f := t.checkout.Changes(dir, bases[repo])
		if branch == "" {
			branch = b
		}
		for _, line := range c {
			commits = append(commits, repo+": "+line)
		}
		for _, name := range f {
			files = append(files, repo+"/"+name)
		}
		if bases[repo] != "" {
			made = append(made, t.checkout.Made(dir, bases[repo])...)
		}
	}
	return branch, commits[:min(len(commits), maxEach)], files[:min(len(files), maxEach)], made
}

// worktrees is the folder of each of a set's worktrees, in the order of
// their repositories, or nil for a helper in no set.
func (c *child) worktrees() []string {
	if len(c.Bases) == 0 {
		return nil
	}
	var out []string
	for _, repo := range slices.Sorted(maps.Keys(c.Bases)) {
		out = append(out, filepath.Join(c.Checkout, filepath.FromSlash(repo)))
	}
	return out
}
