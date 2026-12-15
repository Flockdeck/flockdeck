package spawn

// What a helper in a worktree set changed: each repository's worktree is read
// on its own, and what it gives is named by the repository.

import (
	"context"
	"maps"
	"slices"

	"github.com/jmwri/flockdeck/ide/internal/vcs"
)

// maxEach is the most commits or files a helper's result lists.
const maxEach = 200

// setChanges is Changes and Made for a helper in the worktree set at set,
// whose worktree of each repository started at bases[repo]. Files are named
// by their path in the set, as in the project folder, and commits by their
// repository first; the branch is the one each worktree is on.
func (t *Team) setChanges(ctx context.Context, set string, bases map[string]string) (branch string, commits, files, made []string, err error) {
	commits, files = []string{}, []string{}
	for _, repo := range slices.Sorted(maps.Keys(bases)) {
		dir := vcs.SetMember(set, repo)
		b, c, f, cerr := t.checkout.Changes(ctx, dir, bases[repo])
		if cerr != nil && err == nil {
			err = cerr
		}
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
			m, merr := t.checkout.Made(ctx, dir, bases[repo])
			if merr != nil && err == nil {
				err = merr
			}
			made = append(made, m...)
		}
	}
	return branch, commits[:min(len(commits), maxEach)], files[:min(len(files), maxEach)], made, err
}

// worktrees is the folder of each of a set's worktrees, in the order of
// their repositories, or nil for a helper in no set.
func (c *child) worktrees() []string {
	if len(c.Bases) == 0 {
		return nil
	}
	var out []string
	for _, repo := range slices.Sorted(maps.Keys(c.Bases)) {
		out = append(out, vcs.SetMember(c.Checkout, repo))
	}
	return out
}
