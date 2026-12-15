package files

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// The repositories of a folder that holds them are those up to three folders
// down with a .git folder of their own; packages, hidden folders and linked
// worktrees are not among them. A folder in a repository has that one only.
func TestTheRepositoriesOfAProjectFolderAreFound(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	git(t, filepath.Join(root, "api"), "worktree", "add", "-q", "-b", "topic", filepath.Join(root, "api-topic"))
	got := Repos(root)
	want := []proto.Repo{{Path: "api", Branch: "main"}, {Path: "libs/shared", Branch: "main"}, {Path: "web", Branch: "main"}}
	if !slices.Equal(got, want) {
		t.Fatalf("Repos = %+v, want %+v", got, want)
	}
	if got := Repos(filepath.Join(root, "api")); !slices.Equal(got, []proto.Repo{{Path: "", Branch: "main"}}) {
		t.Fatalf("a repository's own folder: %+v", got)
	}
	if got := Repos(filepath.Join(root, "api", "out")); len(got) != 1 || got[0].Path != "" {
		t.Fatalf("a folder inside a repository: %+v", got)
	}
}

// Repo names a repository inside the project folder and nothing else: not a
// folder outside it, not one without a .git folder, not a linked worktree.
func TestRepoDirTakesOnlyARepositoryOfTheProject(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	git(t, filepath.Join(root, "api"), "worktree", "add", "-q", "-b", "topic", filepath.Join(root, "api-topic"))
	for repo, want := range map[string]string{"": root, "api": filepath.Join(root, "api"), "libs/shared": filepath.Join(root, "libs", "shared")} {
		if got, err := RepoDir(root, repo); err != nil || got != want {
			t.Errorf("RepoDir(%q) = %q, %v; want %q", repo, got, err, want)
		}
	}
	outside := t.TempDir()
	git(t, outside, "init", "-q")
	link := filepath.Join(root, "linked")
	linked := os.Symlink(outside, link) == nil
	for _, repo := range []string{"libs", "notes.md", "api-topic", "../" + filepath.Base(outside), "api/../web", "api/.git", "/api", `api\out`, "missing", "linked"} {
		if repo == "linked" && !linked {
			continue
		}
		if got, err := RepoDir(root, repo); err == nil {
			t.Errorf("RepoDir(%q) = %q, want it refused", repo, got)
		}
	}
}

// A request names a repository of the project by Repo, or one of its
// worktrees by path alone, as a session's folder is named.
func TestACheckoutCanBeARepositoryInTheProjectOrItsWorktree(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	tree := filepath.Join(root, "api-topic")
	git(t, filepath.Join(root, "api"), "worktree", "add", "-q", "-b", "topic", tree)
	p, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	x, err := p.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	same := func(a, b string) bool { return SameDir(a, b) }
	for _, c := range []proto.CheckoutParams{
		{ProjectID: x.ID, Repo: "api"},
		{ProjectID: x.ID, Repo: "api", Checkout: tree},
		{ProjectID: x.ID, Checkout: tree},
		{ProjectID: x.ID, Checkout: filepath.Join(root, "web")},
	} {
		got, err := p.Checkout(c)
		want := filepath.Join(root, "api")
		if c.Checkout != "" {
			want = c.Checkout
		}
		if err != nil || !same(got, want) {
			t.Errorf("Checkout(%+v) = %q, %v; want %q", c, got, err, want)
		}
	}
	for _, c := range []proto.CheckoutParams{
		{ProjectID: x.ID, Repo: "web", Checkout: tree},
		{ProjectID: x.ID, Checkout: filepath.Join(root, "libs")},
		{ProjectID: x.ID, Repo: "notes.md"},
	} {
		if got, err := p.Checkout(c); err == nil {
			t.Errorf("Checkout(%+v) = %q, want it refused", c, got)
		}
	}
}

// A repository's own folder, which the window names for each repository it
// shows, is resolved without running git: two runs of it on every read were
// most of what reading a repository's changes cost on Windows.
func TestARepositorysFolderIsResolvedWithoutGit(t *testing.T) {
	root := gittest.MultiRepo(t)
	p, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	x, err := p.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	runs := gittest.Runs(t, func() {
		got, err = p.Checkout(proto.CheckoutParams{ProjectID: x.ID, Checkout: filepath.Join(root, "libs", "shared")})
	})
	if err != nil || !SameDir(got, filepath.Join(root, "libs", "shared")) {
		t.Fatalf("got %q, %v", got, err)
	}
	if len(runs) != 0 {
		t.Errorf("ran git: %q", runs)
	}
}

// The folders alone take a path for a repository only where git would answer
// the same: each layout git makes is built in a project folder, and where
// RepoDir takes one, git's common directory for it is its own .git.
func TestRepoDirAgreesWithGitOnEachLayout(t *testing.T) {
	root := gittest.MultiRepo(t)
	api := filepath.Join(root, "api")
	// A linked worktree, whose .git is a file naming its git directory.
	git(t, api, "worktree", "add", "-q", "-b", "topic", filepath.Join(root, "api-topic"))
	// A submodule, whose .git is a file naming the parent's .git/modules.
	git(t, api, "-c", "protocol.file.allow=always", "submodule", "add", "-q", filepath.Join(root, "web"), "sub")
	// A bare repository with a worktree of its own.
	git(t, root, "clone", "-q", "--bare", filepath.Join(root, "web"), "shared.git")
	git(t, filepath.Join(root, "shared.git"), "worktree", "add", "-q", filepath.Join(root, "shared-main"))
	for _, c := range []struct {
		rel   string
		taken bool
	}{
		{"api", true}, {"libs/shared", true},
		{"api-topic", false}, {"api/sub", false}, {"shared.git", false}, {"shared-main", false},
	} {
		dir, err := RepoDir(root, c.rel)
		if (err == nil) != c.taken {
			t.Errorf("RepoDir(%q) = %q, %v; taken %v", c.rel, dir, err, c.taken)
			continue
		}
		if !c.taken {
			continue
		}
		common, err := gitx.CommonDir(dir)
		if err != nil || !SameDir(common, filepath.Join(dir, ".git")) {
			t.Errorf("%s: git's common dir is %q, %v", c.rel, common, err)
		}
	}
}

// Paths of a folder of repositories go to the repository that holds each,
// relative to it.
func TestPathsAreSplitByTheirRepository(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	got := SplitByRepo(root, []string{"api/a.go", "notes.md", "libs/shared/x/y.go", "api/b/c.go", "libs/z.txt"})
	want := []RepoPart{
		{Repo: "api", Rels: []string{"a.go", "b/c.go"}},
		{Repo: "", Rels: []string{"notes.md", "libs/z.txt"}},
		{Repo: "libs/shared", Rels: []string{"x/y.go"}},
	}
	if !slices.EqualFunc(got, want, func(a, b RepoPart) bool { return a.Repo == b.Repo && slices.Equal(a.Rels, b.Rels) }) {
		t.Fatalf("SplitByRepo = %+v, want %+v", got, want)
	}
}

// Search in a folder of repositories leaves out what each repository's git
// ignores, as it does in one repository.
func TestSearchLeavesOutWhatEachRepositoryIgnores(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	res, err := Names(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"notes.md", "api/README.md", "libs/shared/.gitignore", "web/README.md"} {
		if !slices.Contains(res.Paths, want) {
			t.Errorf("%s is not listed: %v", want, res.Paths)
		}
	}
	for _, p := range res.Paths {
		if filepath.Base(filepath.Dir(p)) == "out" || filepath.Dir(p) == "node_modules" {
			t.Errorf("%s is listed", p)
		}
	}
}

// A project folder opened through a link (a junction on Windows) still
// knows a worktree of one of its repositories by path alone, though git
// names that repository by the folder the link leads to.
func TestAWorktreeIsFoundInAProjectOpenedThroughALink(t *testing.T) {
	t.Parallel()
	real := gittest.MultiRepo(t)
	link := filepath.Join(t.TempDir(), "linked")
	linkDir(t, real, link)
	tree := filepath.Join(real, "api-topic")
	git(t, filepath.Join(real, "api"), "worktree", "add", "-q", "-b", "topic", tree)
	p, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	x, err := p.Open(link)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Checkout(proto.CheckoutParams{ProjectID: x.ID, Checkout: tree})
	if err != nil || !SameDir(got, tree) {
		t.Fatalf("Checkout(%q) in a project opened at %q = %q, %v", tree, x.Root, got, err)
	}
}

// A repository whose refs are kept in reftable has "refs/heads/.invalid" in
// its .git/HEAD file, a name no branch can have, and that is not given as
// its branch.
func TestTheBranchOfAReftableRepositoryIsNotItsPlaceholder(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	git(t, filepath.Join(root, "web"), "config", "core.repositoryformatversion", "1")
	git(t, filepath.Join(root, "web"), "config", "extensions.refStorage", "reftable")
	if err := os.WriteFile(filepath.Join(root, "web", ".git", "HEAD"), []byte("ref: refs/heads/.invalid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, r := range Repos(root) {
		if r.Path == "web" && r.Branch == ".invalid" {
			t.Fatalf("web's branch is %q", r.Branch)
		}
	}
}

// A worktree of one of the repositories, made beside it in the folder as New
// worktree makes one, is listed as git lists it. Its .git is a file, so it
// was walked as a plain folder: its build output and the .git file itself
// were listed and searched.
func TestSearchLeavesOutWhatAWorktreeInTheFolderIgnores(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	topic := filepath.Join(root, "api-topic")
	git(t, filepath.Join(root, "api"), "worktree", "add", "-q", "-b", "topic", topic)
	if err := os.MkdirAll(filepath.Join(topic, "out"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(topic, "out", "build.log"), []byte("built\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Names(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Paths, "api-topic/README.md") {
		t.Errorf("the worktree's README.md is not listed: %v", res.Paths)
	}
	for _, p := range []string{"api-topic/out/build.log", "api-topic/.git"} {
		if slices.Contains(res.Paths, p) {
			t.Errorf("%s is listed", p)
		}
	}
}

// A repository of the folder that git cannot list is left out, as listFiles
// says, rather than walked as a plain folder with nothing ignored.
func TestSearchLeavesOutARepositoryGitCannotList(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	broken := filepath.Join(root, "broken")
	if err := os.MkdirAll(filepath.Join(broken, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "secret.log"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Names(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(res.Paths, "broken/secret.log") {
		t.Errorf("a file of a repository git cannot list is listed: %v", res.Paths)
	}
	if !slices.Contains(res.Paths, "api/README.md") {
		t.Errorf("the other repositories are not listed: %v", res.Paths)
	}
}

// On a file system that ignores case, a repository named in another case is
// the one found there, named as it is on disk.
func TestARepositoryNamedInAnotherCaseIsNamedAsOnDisk(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	if _, err := os.Lstat(filepath.Join(root, "API")); err != nil {
		t.Skip("this file system tells case apart")
	}
	for repo, want := range map[string]string{"API": "api", "Libs/SHARED": "libs/shared", "web": "web"} {
		got, err := CanonicalRepo(root, repo)
		if err != nil || got != want {
			t.Errorf("CanonicalRepo(%q) = %q, %v; want %q", repo, got, err, want)
		}
		if dir, err := RepoDir(root, repo); err != nil || dir != filepath.Join(root, filepath.FromSlash(want)) {
			t.Errorf("RepoDir(%q) = %q, %v", repo, dir, err)
		}
	}
}

// The checkouts of a folder of them are listed a few at once. The names
// still come in the folder's order, each checkout's under its folder, and a
// limit cuts the list where it would have cut it listed one at a time.
func TestTheNamesOfAFolderOfReposKeepTheirOrder(t *testing.T) {
	root := gittest.MultiRepo(t)
	all, err := Names(context.Background(), root)
	if err != nil || all.Truncated {
		t.Fatal(all, err)
	}
	for _, want := range []string{"api/README.md", "libs/shared/README.md", "notes.md", "web/README.md"} {
		if !slices.Contains(all.Paths, want) {
			t.Fatalf("%s is not among %v", want, all.Paths)
		}
	}
	if !slices.IsSorted(all.Paths) {
		t.Fatalf("not in the folder's order: %v", all.Paths)
	}
	defer func(n int) { maxListed = n }(maxListed)
	for n := 1; n < len(all.Paths); n++ {
		maxListed = n
		cut, err := Names(context.Background(), root)
		if err != nil || !cut.Truncated || !slices.Equal(cut.Paths, all.Paths[:n]) {
			t.Fatalf("at most %d: %v, cut %v, %v", n, cut.Paths, cut.Truncated, err)
		}
	}
}
