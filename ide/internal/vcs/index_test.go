package vcs

import (
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/gitx/gitxtest"
)

// Reading a working tree an agent may be using leaves its index alone: git
// diff would rewrite it on finding stale stat data, taking index.lock under
// the agent's own git commands. A file whose stat data is stale but whose
// content is unchanged is not a change, and one whose size and stat data
// match but whose content does not is still one.
func TestReadingTheWorkingTreeLeavesTheIndexAlone(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "two\n")
	reads := map[string]func() string{
		"the diff to stage": func() string { d, _ := Diff(ctx, work, "a.txt", Unstaged); return d.Diff },
		"the diff since the commit": func() string {
			d, _ := Diff(ctx, work, "a.txt", SinceCommit)
			return d.Diff
		},
		"the patch": func() string { d, _ := Patch(ctx, work, []string{"a.txt"}); return d.Diff },
		"the files differing from a commit": func() string {
			d, _ := WorktreeDiff(ctx, work, "HEAD")
			var names []string
			for _, f := range d.Files {
				names = append(names, f.Path)
			}
			return strings.Join(names, ",")
		},
	}
	for name, read := range reads {
		unchanged := gitxtest.StaleStat(t, work, "old name.txt", "a.txt")
		got := read()
		unchanged()
		if !strings.Contains(got, "a.txt") || strings.Contains(got, "old name.txt") {
			t.Errorf("%s: %q", name, got)
		}
	}
}
