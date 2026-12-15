package vcs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// A set is one branch in each repository named, laid out beside the project
// folder as the repositories are laid out in it, and each of its worktrees is
// listed with its own repository's.
func TestAWorktreeSetHasTheBranchInEachRepository(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	set, err := NewWorktreeSet(ctx, root, []string{"api", "libs/shared"}, "login")
	if err != nil {
		t.Fatal(err)
	}
	if want := root + "-login"; set != want {
		t.Fatalf("the set is at %q, want %q", set, want)
	}
	if got := files.SetMembers(root, set); !slices.Equal(got, []string{"api", "libs/shared"}) {
		t.Fatalf("the set holds %q", got)
	}
	for _, r := range []string{"api", "libs/shared"} {
		trees, err := Worktrees(ctx, filepath.Join(root, filepath.FromSlash(r)), nil)
		if err != nil || len(trees) != 2 || !files.SameDir(trees[1].Path, filepath.Join(set, filepath.FromSlash(r))) || trees[1].Branch != "login" {
			t.Fatalf("%s's worktrees: %+v, %v", r, trees, err)
		}
	}
	if _, err := os.Stat(filepath.Join(set, "web")); err == nil {
		t.Fatal("web, not named, has a worktree in the set")
	}
}

// A name taken in one repository refuses the set before anything is made, and
// a worktree git refuses takes the ones made before it away with their
// branches.
func TestAWorktreeSetThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	git(t, filepath.Join(root, "web"), "branch", "login")
	if _, err := NewWorktreeSet(ctx, root, []string{"api", "web"}, "login"); err == nil {
		t.Fatal("a branch name web has was taken")
	} else if e, ok := err.(*proto.Error); !ok || e.Message != "web: a branch with this name already exists" {
		t.Fatalf("the error does not name the repository: %v", err)
	}
	if _, err := os.Stat(root + "-login"); err == nil {
		t.Fatal("a refused set left its folder")
	}

	// git cannot keep a worktree in web, whose .git/worktrees is a file:
	// api's worktree, made first, goes again.
	if err := os.WriteFile(filepath.Join(root, "web", ".git", "worktrees"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewWorktreeSet(ctx, root, []string{"api", "web"}, "fix"); err == nil {
		t.Fatal("web's worktree was made where git keeps none")
	}
	if _, err := os.Stat(root + "-fix"); err == nil {
		t.Fatal("the set's folder was left")
	}
	if out := gittest.Run(t, filepath.Join(root, "api"), "branch", "--list", "fix"); out != "" {
		t.Fatalf("api's branch was left: %q", out)
	}
	for _, repos := range [][]string{{"api"}, {"api", "API"}, {"api", "notes.md"}} {
		if _, err := NewWorktreeSet(ctx, root, repos, "other"); err == nil {
			t.Errorf("a set of %q was made", repos)
		}
	}
}

// Removing a set's worktrees one by one takes its folder with the last, and
// leaves a worktree that is in no set where it was.
func TestTheLastWorktreeOfASetTakesItsFolder(t *testing.T) {
	t.Parallel()
	root, c := multiRepoServer(t)
	set, err := NewWorktreeSet(ctx, root, []string{"api", "libs/shared"}, "login")
	if err != nil {
		t.Fatal(err)
	}
	remove := func(repo, path string) {
		t.Helper()
		p := proto.WorktreeRemoveParams{RepoParams: proto.RepoParams{ProjectID: "p", Repo: repo}, Path: path}
		if e := c.Call("vcs.worktrees.remove", p, nil); e != nil {
			t.Fatal(e)
		}
	}
	remove("libs/shared", filepath.Join(set, "libs", "shared"))
	if _, err := os.Stat(filepath.Join(set, "libs")); err == nil {
		t.Fatal("the folder libs/shared was in is left empty")
	}
	if _, err := os.Stat(set); err != nil {
		t.Fatal("the set went with a worktree still in it")
	}
	remove("api", filepath.Join(set, "api"))
	if _, err := os.Stat(set); err == nil {
		t.Fatal("the set's folder is left empty")
	}

	beside, err := NewWorktree(ctx, filepath.Join(root, "web"), "topic")
	if err != nil {
		t.Fatal(err)
	}
	remove("web", beside)
	if _, err := os.Stat(root); err != nil {
		t.Fatal("the project folder went")
	}
}

// git cannot keep a branch a/b beside a branch a, or a beside a/b. A name
// that clashes so in one repository refuses the set before a worktree is
// made, with the branch in the way named, as a name taken is.
func TestAWorktreeSetRefusesANameThatClashesWithABranch(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	git(t, filepath.Join(root, "web"), "branch", "feat")
	git(t, filepath.Join(root, "web"), "branch", "fix/login")
	for branch, want := range map[string]string{
		"feat/login": "web: the branch feat is in the way of feat/login",
		"fix":        "web: the branch fix/login is in the way of fix",
	} {
		_, err := NewWorktreeSet(ctx, root, []string{"api", "web"}, branch)
		if e, ok := err.(*proto.Error); !ok || e.Code != proto.CodeInvalid || e.Message != want {
			t.Errorf("%s: %v, want %q", branch, err, want)
		}
		if out := gittest.Run(t, filepath.Join(root, "api"), "branch", "--list", branch); out != "" {
			t.Errorf("%s: api's branch was left: %q", branch, out)
		}
	}
	if _, err := NewWorktreeSet(ctx, root, []string{"api", "web"}, "feature"); err != nil {
		t.Errorf("a name that only starts like another branch's: %v", err)
	}
}

// A repository inside another's folder would have its worktree inside the
// other's worktree in the set, where removing the outer one, with the inner
// one ignored, deletes the inner one's work. Such a set is refused.
// The project folder is given as Windows runners name their temp folder, by
// its 8.3 name; on macOS t.TempDir is already under /var, a link to
// /private/var.
func TestAWorktreeSetRefusesARepositoryInsideAnother(t *testing.T) {
	t.Parallel()
	root := shortName(t, gittest.MultiRepo(t))
	inner := filepath.Join(root, "api", "vendor", "lib")
	if err := os.MkdirAll(inner, 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, inner, "init", "-q", "--initial-branch=main")
	setup(t, inner)
	write(t, inner, "lib.go", "package lib\n")
	commitAll(t, inner, "first")
	_, err := NewWorktreeSet(ctx, root, []string{"api", "api/vendor/lib"}, "login")
	if e, ok := err.(*proto.Error); !ok || e.Code != proto.CodeInvalid || e.Message != "api/vendor/lib is inside api" {
		t.Fatalf("a set of a repository and one inside it: %v", err)
	}
	if _, err := os.Stat(root + "-login"); err == nil {
		t.Fatal("a refused set left its folder")
	}
}

// The worktrees a failed set takes away again go whatever happens to the
// call: a client that hangs up while they are undone left their branches, and
// the same name was then refused. One whose folder cannot be removed, a file
// held open in it, is named in the error for the user to delete, and git's
// record of it goes, so that its branch goes and the name can be used again.
func TestAFailedSetIsUndoneWhenTheCallerGoesOrAFolderStays(t *testing.T) {
	for _, held := range []bool{false, true} {
		root := gittest.MultiRepo(t)
		web := filepath.Join(root, "web", ".git", "worktrees")
		if err := os.WriteFile(web, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		call, hangUp := context.WithCancel(ctx)
		removeMember = func(dir, path string) error {
			hangUp()
			if held {
				return errors.New("the process cannot access the file because it is being used by another process")
			}
			return gitx.Remove(dir, path, true)
		}
		removeFolder = func(path string) error {
			if held {
				return errors.New("held open")
			}
			return os.RemoveAll(path)
		}
		t.Cleanup(func() { removeMember, removeFolder = removeSetMember, os.RemoveAll })
		_, err := NewWorktreeSet(call, root, []string{"api", "web"}, "fix")
		if err == nil {
			t.Fatal("web's worktree was made where git keeps none")
		}
		left := filepath.Join(root+"-fix", "api")
		if e, ok := err.(*proto.Error); held && (!ok || !strings.Contains(e.Message, left+" could not be removed")) {
			t.Errorf("the folder left is not named: %v", err)
		}
		if out := gittest.Run(t, filepath.Join(root, "api"), "branch", "--list", "fix"); out != "" {
			t.Errorf("held %v: api's branch was left: %q", held, out)
		}
		removeMember, removeFolder = removeSetMember, os.RemoveAll
		if err := os.Remove(web); err != nil {
			t.Fatal(err)
		}
		if _, err := NewWorktreeSet(ctx, root, []string{"api", "web"}, "fix"); err != nil {
			t.Errorf("held %v: the name again: %v", held, err)
		}
	}
}

// A set's own folder is no repository. Asked of it, git's own refusal read
// "not a git repository" on a helper's branch page; the answer names the
// worktrees to open instead.
func TestASetsFolderIsRefusedWithItsWorktreesNamed(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	set, err := NewWorktreeSet(ctx, root, []string{"api", "libs/shared"}, "login")
	if err != nil {
		t.Fatal(err)
	}
	want := "this folder holds a worktree of each of api and libs/shared: open one of them"
	_, err = Status(ctx, "p", set)
	if e, ok := err.(*proto.Error); !ok || e.Message != want {
		t.Errorf("status: %v", err)
	}
	_, err = BranchSummary(ctx, set, filepath.Join(root, "api"), 10)
	if e, ok := err.(*proto.Error); !ok || e.Message != want {
		t.Errorf("branch summary: %v", err)
	}
}

// A folder in no repository is refused with the reason not_repo, which a
// client reads in place of the message's words.
func TestAFolderWithoutGitIsRefusedWithItsReason(t *testing.T) {
	t.Parallel()
	_, err := Status(ctx, "p", t.TempDir())
	if e, ok := err.(*proto.Error); !ok || e.Code != proto.CodeNotFound || e.Reason != proto.ReasonNotRepo {
		t.Errorf("status: %#v", err)
	}
}
