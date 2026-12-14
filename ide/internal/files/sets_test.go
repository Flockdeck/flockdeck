package files

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// workSet makes a worktree set of root's repositories named, on branch, as
// the host makes one: a folder beside root holding each one's worktree at its
// own path.
func workSet(t *testing.T, root, branch string, repos ...string) string {
	t.Helper()
	set := root + "-" + branch
	for _, r := range repos {
		git(t, filepath.Join(root, filepath.FromSlash(r)), "worktree", "add", "-q", "-b", branch, filepath.Join(set, filepath.FromSlash(r)))
	}
	return set
}

// A set is known by what it holds: worktrees of the project's repositories,
// each at its repository's own path, and nothing else that git owns.
func TestAWorktreeSetIsKnownByItsWorktrees(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	set := workSet(t, root, "login", "api", "libs/shared")
	if got := SetMembers(root, set); !slices.Equal(got, []string{"api", "libs/shared"}) {
		t.Fatalf("SetMembers = %q", got)
	}

	// A worktree at another repository's path is not that repository's.
	swapped := root + "-swapped"
	git(t, filepath.Join(root, "api"), "worktree", "add", "-q", "-b", "swapped", filepath.Join(swapped, "web"))
	// A folder holding a repository of its own as well.
	mixed := workSet(t, root, "mixed", "web")
	if err := os.MkdirAll(filepath.Join(mixed, "other"), 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, filepath.Join(mixed, "other"), "init", "-q")
	// A folder with no worktree, and one that is not beside the project.
	empty := root + "-empty"
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "set")
	git(t, filepath.Join(root, "web"), "worktree", "add", "-q", "-b", "inside", filepath.Join(inside, "web"))
	for name, dir := range map[string]string{
		"swapped": swapped, "mixed": mixed, "empty": empty, "inside the project": inside,
		"the project folder": root, "a worktree": filepath.Join(set, "api"), "relative": filepath.Base(set),
	} {
		if got := SetMembers(root, dir); got != nil {
			t.Errorf("%s: SetMembers = %q, want none", name, got)
		}
	}
}

// A session in a set names it by path alone, and the host takes it as the
// project's, while a folder that only sits beside the project is refused.
func TestAWorktreeSetIsACheckoutOfTheProject(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	set := workSet(t, root, "login", "api", "web")
	p, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	x, err := p.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Checkout(proto.CheckoutParams{ProjectID: x.ID, Checkout: set}); err != nil || !SameDir(got, set) {
		t.Fatalf("the set: %q, %v", got, err)
	}
	if got, err := p.Checkout(proto.CheckoutParams{ProjectID: x.ID, Checkout: filepath.Join(set, "web")}); err != nil || !SameDir(got, filepath.Join(set, "web")) {
		t.Fatalf("a worktree in the set: %q, %v", got, err)
	}
	if got, err := p.Checkout(proto.CheckoutParams{ProjectID: x.ID, Repo: "api", Checkout: set}); err == nil {
		t.Fatalf("the set as a checkout of api: %q", got)
	}
	empty := root + "-empty"
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Checkout(proto.CheckoutParams{ProjectID: x.ID, Checkout: empty}); err == nil {
		t.Fatalf("a folder beside the project: %q", got)
	}
}

// A set stays a set when one of its repositories is renamed or deleted in the
// project folder: its worktree still names where the repository was. Read as
// no set, a helper's folder was refused as a checkout and its other worktrees
// could be removed while it ran.
func TestAWorktreeSetOutlivesAMovedRepository(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	set := workSet(t, root, "login", "api", "web", "libs/shared")
	if err := os.Rename(filepath.Join(root, "web"), filepath.Join(root, "frontend")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "libs")); err != nil {
		t.Fatal(err)
	}
	if got := SetMembers(root, set); !slices.Equal(got, []string{"api", "libs/shared", "web"}) {
		t.Fatalf("SetMembers = %q", got)
	}

	// With none of its repositories left, it is not a set.
	if err := os.RemoveAll(filepath.Join(root, "api")); err != nil {
		t.Fatal(err)
	}
	if got := SetMembers(root, set); got != nil {
		t.Fatalf("with no repository left: SetMembers = %q", got)
	}
}

// git 2.48 and later, with worktree.useRelativePaths, write a worktree's .git
// file with a path from the worktree. A set made so is a set.
func TestAWorktreeSetWithRelativePathsIsASet(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	set := workSet(t, root, "login", "api", "web")
	for _, r := range []string{"api", "web"} {
		tree := filepath.Join(set, r)
		rel, err := filepath.Rel(tree, filepath.Join(root, r, ".git", "worktrees", r))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: "+filepath.ToSlash(rel)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := SetMembers(root, set); !slices.Equal(got, []string{"api", "web"}) {
		t.Fatalf("SetMembers = %q", got)
	}
}
