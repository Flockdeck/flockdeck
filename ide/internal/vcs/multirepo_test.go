package vcs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// multiRepoServer serves the vcs methods on a folder of repositories, with
// a resolver that takes Repo as the host's does.
func multiRepoServer(t *testing.T) (root string, c *apitest.Client) {
	t.Helper()
	root = gittest.MultiRepo(t)
	srv := api.New(api.Options{})
	resolve := func(p proto.CheckoutParams) (string, error) {
		dir, err := files.RepoDir(root, p.Repo)
		if err != nil || p.Checkout == "" {
			return dir, err
		}
		return p.Checkout, nil
	}
	Register(srv, resolve, noHistory{}, nil, nil)
	RegisterWorktrees(srv, resolve, nil, &Removals{}, nil)
	return root, apitest.Connect(t, srv, ctx, proto.RoleOwner)
}

// In a folder of repositories each git method acts on the repository its
// request names: status, commit and the worktrees are each repository's own.
func TestEachRepositoryOfAFolderHasItsOwnGit(t *testing.T) {
	t.Parallel()
	root, c := multiRepoServer(t)
	var repos proto.RepoList
	if e := c.Call("vcs.repos", proto.ProjectParams{ProjectID: "p"}, &repos); e != nil {
		t.Fatal(e)
	}
	if got := len(repos.Repos); got != 3 {
		t.Fatalf("vcs.repos = %+v", repos.Repos)
	}
	write(t, filepath.Join(root, "api"), "main.go", "package main\n")
	write(t, filepath.Join(root, "web"), "app.ts", "export {}\n")
	var st proto.StatusResult
	if e := c.Call("vcs.status", proto.CheckoutParams{ProjectID: "p"}, &st); e == nil || e.Code != proto.CodeNotFound {
		t.Fatalf("the project folder, which is no repository: %+v, %v", st, e)
	}
	api := proto.CheckoutParams{ProjectID: "p", Repo: "api"}
	if e := c.Call("vcs.status", api, &st); e != nil || len(st.Changes) != 1 || st.Changes[0].Path != "main.go" || st.Checkout.Branch != "main" {
		t.Fatalf("api's status: %+v, %v", st, e)
	}
	if e := c.Call("vcs.commit", proto.CommitParams{PathsParams: proto.PathsParams{CheckoutParams: api, Paths: []string{"main.go"}}, Message: "main"}, nil); e != nil {
		t.Fatal(e)
	}
	if e := c.Call("vcs.status", api, &st); e != nil || len(st.Changes) != 0 {
		t.Fatalf("api after its commit: %+v, %v", st, e)
	}
	web := proto.CheckoutParams{ProjectID: "p", Repo: "web"}
	if e := c.Call("vcs.status", web, &st); e != nil || len(st.Changes) != 1 || st.Changes[0].Path != "app.ts" {
		t.Fatalf("web's status after api's commit: %+v, %v", st, e)
	}

	var tree proto.Worktree
	if e := c.Call("vcs.worktrees.create", proto.WorktreeCreateParams{RepoParams: proto.RepoParams{ProjectID: "p", Repo: "web"}, Branch: "topic"}, &tree); e != nil {
		t.Fatal(e)
	}
	if filepath.Dir(tree.Path) != root || filepath.Base(tree.Path) == "topic" {
		t.Errorf("web's worktree is at %s, want a sibling of web in the project folder", tree.Path)
	}
	// The branch is compared with web's own checkout, which it merges into.
	write(t, tree.Path, "topic.ts", "export {}\n")
	git(t, tree.Path, "add", "-A")
	git(t, tree.Path, "commit", "-q", "-m", "topic")
	var sum proto.BranchSummary
	if e := c.Call("vcs.branchSummary", proto.CheckoutParams{ProjectID: "p", Checkout: tree.Path}, &sum); e != nil || sum.Total != 1 {
		t.Errorf("the branch's summary: %+v, %v", sum, e)
	}
	var branches proto.BranchList
	if e := c.Call("vcs.branches", proto.RepoParams{ProjectID: "p", Repo: "web"}, &branches); e != nil || len(branches.Branches) != 2 {
		t.Errorf("web's branches: %+v, %v", branches, e)
	}
	var list proto.WorktreeList
	if e := c.Call("vcs.worktrees.list", proto.RepoParams{ProjectID: "p", Repo: "web"}, &list); e != nil {
		t.Fatal(e)
	}
	if !slices.ContainsFunc(list.Worktrees, func(w proto.Worktree) bool { return w.Branch == "topic" }) {
		t.Errorf("web's worktrees: %+v", list.Worktrees)
	}
	if e := c.Call("vcs.worktrees.list", proto.RepoParams{ProjectID: "p", Repo: "api"}, &list); e != nil || len(list.Worktrees) != 1 {
		t.Errorf("api's worktrees: %+v, %v", list.Worktrees, e)
	}
}

// A commit made outside the IDE in any repository of the folder is reported
// for that repository, and a repository cloned into the folder is noticed
// once the folder is looked through again.
func TestRefWatcherWatchesEveryRepositoryOfAFolder(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	var moved []proto.CheckoutParams
	var regrouped []string
	clock := time.Now()
	w := NewRefWatcher(func(r proto.CheckoutParams) { moved = append(moved, r) }, func(id string) { regrouped = append(regrouped, id) })
	w.now = func() time.Time { return clock }
	if got := w.Track("p", root); len(got) != 3 {
		t.Fatalf("tracked %+v", got)
	}
	write(t, filepath.Join(root, "web"), "app.ts", "x\n")
	git(t, filepath.Join(root, "web"), "add", "-A")
	git(t, filepath.Join(root, "web"), "commit", "-q", "-m", "app")
	w.Poll()
	if !slices.Equal(moved, []proto.CheckoutParams{{ProjectID: "p", Repo: "web", Checkout: filepath.Join(root, "web")}}) || len(regrouped) != 0 {
		t.Fatalf("after a commit in web: moved %v, regrouped %v", moved, regrouped)
	}
	git(t, root, "init", "-q", "docs")
	w.Poll()
	if len(regrouped) != 0 {
		t.Fatal("the folder was looked through again before repoRescan")
	}
	clock = clock.Add(repoRescan)
	w.Poll()
	if !slices.Equal(regrouped, []string{"p"}) {
		t.Fatalf("a new repository was not noticed: %v", regrouped)
	}
	if got := w.Track("p", root); len(got) != 4 {
		t.Fatalf("after the new repository: %+v", got)
	}
}

// A project that is one repository is not looked through again every
// repoRescan, which runs git twice, while that repository is still there;
// once it is gone, the folder is looked through.
func TestRefWatcherLooksForNoOtherRepositoriesOfOneRepository(t *testing.T) {
	t.Parallel()
	work := filepath.Join(gittest.MultiRepo(t), "api")
	var regrouped []string
	clock := time.Now()
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(id string) { regrouped = append(regrouped, id) })
	w.now = func() time.Time { return clock }
	looks := 0
	w.find = func(root string) []proto.Repo {
		looks++
		return files.Repos(root)
	}
	w.Track("p", work)
	for range 3 {
		clock = clock.Add(repoRescan)
		w.Poll()
	}
	if looks != 1 {
		t.Fatalf("the folder was looked through %d times", looks)
	}
	if err := os.Rename(filepath.Join(work, ".git"), filepath.Join(work, "was-git")); err != nil {
		t.Fatal(err)
	}
	w.Poll()
	if looks != 2 || !slices.Equal(regrouped, []string{"p"}) {
		t.Fatalf("once the repository was gone: %d looks, regrouped %v", looks, regrouped)
	}
}

// A project folder may be a folder inside its repository's checkout. A
// branch of that repository merges into the project folder, as it did before
// a folder could hold several repositories, and not into the checkout's top,
// which clients do not know as the project's.
func TestABranchMergesIntoAProjectFolderInsideItsRepository(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	project := filepath.Join(work, "sub")
	write(t, project, "s.txt", "s\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "sub")
	tree, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(p proto.CheckoutParams) (string, error) {
		if p.Checkout == "" {
			return project, nil
		}
		return p.Checkout, nil
	}
	into, err := Main(resolve, proto.CheckoutParams{ProjectID: "p", Checkout: tree}, tree)
	if err != nil || into != project {
		t.Fatalf("a branch merges into %q, %v; want the project folder %q", into, err, project)
	}
}

// A project that is one repository costs no more than it did: its folder is
// not looked through again every repoRescan, which for one repository runs
// git twice, while a folder of repositories still is.
func TestRefWatcherLooksAgainOnlyThroughAFolderOfRepositories(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	folder := gittest.MultiRepo(t)
	looked := map[string]int{}
	clock := time.Now()
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
	w.now = func() time.Time { return clock }
	w.find = func(root string) []proto.Repo {
		looked[root]++
		return files.Repos(root)
	}
	w.Track("one", work)
	w.Track("many", folder)
	clock = clock.Add(repoRescan)
	w.Poll()
	w.Track("one", work)
	if looked[work] != 1 {
		t.Errorf("the folder of a project that is one repository was looked through %d times", looked[work])
	}
	if looked[folder] != 2 {
		t.Errorf("the folder of repositories was looked through %d times, want 2", looked[folder])
	}
}

// A repository that leaves the folder is reported as gone, by vcs.repos, and
// not also as one whose branches moved.
func TestRefWatcherReportsNoMoveForARepositoryThatWent(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	var moved []proto.CheckoutParams
	var regrouped []string
	clock := time.Now()
	w := NewRefWatcher(func(r proto.CheckoutParams) { moved = append(moved, r) }, func(id string) { regrouped = append(regrouped, id) })
	w.now = func() time.Time { return clock }
	w.Track("p", root)
	if err := os.RemoveAll(filepath.Join(root, "web")); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(repoRescan)
	w.Poll()
	if !slices.Equal(regrouped, []string{"p"}) || len(moved) != 0 {
		t.Fatalf("after web went: regrouped %v, moved %v", regrouped, moved)
	}
}

// gitRuns notes each folder and paths the history was told git runs on.
type gitRuns struct{ runs []string }

func (g *gitRuns) Git(dir string, rels []string) func() {
	g.runs = append(g.runs, dir+" "+strings.Join(rels, ","))
	return func() {}
}
func (*gitRuns) CommitSession(string) string { return "" }

// The editor and the file watcher keep the local history of a repository's
// files in a folder of repositories under the project folder, as api/main.go.
// git's work on them is kept there too, whether the request names the
// repository or its folder, so a file's history shows the version a revert
// threw away and the change git made is credited to git. A worktree is a
// checkout of its own.
func TestGitWorkInARepositoryOfAFolderIsKeptInTheProjectFolderHistory(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	resolve := func(p proto.CheckoutParams) (string, error) {
		dir, err := files.RepoDir(root, p.Repo)
		if err != nil || p.Checkout == "" {
			return dir, err
		}
		return p.Checkout, nil
	}
	h := &gitRuns{}
	srv := api.New(api.Options{})
	Register(srv, resolve, h, nil, nil)
	c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
	apiDir := filepath.Join(root, "api")
	tree, err := NewWorktree(ctx, apiDir, "topic")
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []proto.CheckoutParams{{ProjectID: "p", Repo: "api"}, {ProjectID: "p", Checkout: apiDir}, {ProjectID: "p", Checkout: tree}} {
		write(t, resolveOr(t, resolve, at), "README.md", "mine\n")
		if e := c.Call("vcs.revert", proto.PathsParams{CheckoutParams: at, Paths: []string{"README.md"}}, nil); e != nil {
			t.Fatal(e)
		}
	}
	want := []string{root + " api/README.md", root + " api/README.md", tree + " README.md"}
	if !slices.Equal(h.runs, want) {
		t.Errorf("git ran, as the history was told, in\n%q\nwant\n%q", h.runs, want)
	}
}

func resolveOr(t *testing.T, resolve func(proto.CheckoutParams) (string, error), p proto.CheckoutParams) string {
	t.Helper()
	dir, err := resolve(p)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// Where case is ignored, a repository named in another case is answered
// and reported by its name on disk, as vcs.repos lists it.
func TestARepositoryNamedInAnotherCaseIsAnsweredByItsOwnName(t *testing.T) {
	t.Parallel()
	root, c := multiRepoServer(t)
	if _, err := os.Lstat(filepath.Join(root, "API")); err != nil {
		t.Skip("this file system tells case apart")
	}
	var changed []proto.CheckoutParams
	c.OnFrame = func(f proto.Frame) {
		var n proto.Notification
		var p proto.CheckoutParams
		if f.Type == proto.FrameControl && json.Unmarshal(f.Payload, &n) == nil && n.Event == "vcs.changed" && json.Unmarshal(n.Data, &p) == nil {
			changed = append(changed, p)
		}
	}
	var list proto.WorktreeList
	if e := c.Call("vcs.worktrees.list", proto.RepoParams{ProjectID: "p", Repo: "API"}, &list); e != nil || len(list.Worktrees) != 1 || list.Worktrees[0].Repo != "api" {
		t.Fatalf("API's worktrees: %+v, %v", list.Worktrees, e)
	}
	var tree proto.Worktree
	if e := c.Call("vcs.worktrees.create", proto.WorktreeCreateParams{RepoParams: proto.RepoParams{ProjectID: "p", Repo: "Libs/Shared"}, Branch: "topic"}, &tree); e != nil || tree.Repo != "libs/shared" {
		t.Fatalf("the worktree made: %+v, %v", tree, e)
	}
	write(t, filepath.Join(root, "web"), "app.ts", "export {}\n")
	web := proto.CheckoutParams{ProjectID: "p", Repo: "WEB"}
	if e := c.Call("vcs.commit", proto.CommitParams{PathsParams: proto.PathsParams{CheckoutParams: web, Paths: []string{"app.ts"}}, Message: "app"}, nil); e != nil {
		t.Fatal(e)
	}
	if len(changed) == 0 {
		t.Fatal("no vcs.changed")
	}
	for _, p := range changed {
		if p.Repo != "libs/shared" && p.Repo != "web" {
			t.Errorf("vcs.changed named %q", p.Repo)
		}
	}
}

// A branch switched outside the IDE, in a repository of a folder or in a
// project that is one repository, has vcs.repos sent again, and the list
// names the new branch without the folder being looked through again.
func TestRefWatcherReportsABranchSwitch(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	for _, c := range []struct{ root, repo, dir string }{
		{root, "web", filepath.Join(root, "web")},
		{filepath.Join(root, "api"), "", filepath.Join(root, "api")},
	} {
		var regrouped []string
		w := NewRefWatcher(func(proto.CheckoutParams) {}, func(id string) { regrouped = append(regrouped, id) })
		looks := 0
		w.find = func(root string) []proto.Repo {
			looks++
			return files.Repos(root)
		}
		w.Track("p", c.root)
		git(t, c.dir, "switch", "-q", "-c", "other")
		w.Poll()
		if !slices.Equal(regrouped, []string{"p"}) {
			t.Errorf("%s: after a switch, regrouped %v", c.dir, regrouped)
		}
		i := slices.IndexFunc(w.Track("p", c.root), func(r proto.Repo) bool { return r.Path == c.repo })
		if got := w.Track("p", c.root); i < 0 || got[i].Branch != "other" || looks != 1 {
			t.Errorf("%s: after a switch, %+v with %d looks", c.dir, got, looks)
		}
		w.Poll()
		if len(regrouped) != 1 {
			t.Errorf("%s: sent again with nothing switched: %v", c.dir, regrouped)
		}
	}
}

// A project folder with no repository is looked through less and less
// often, up to maxRepoRescan apart, and every repoRescan again once one is
// found there.
func TestRefWatcherBacksOffAFolderWithNoRepository(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	clock := time.Now()
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
	w.now = func() time.Time { return clock }
	looks := 0
	w.find = func(root string) []proto.Repo {
		looks++
		return files.Repos(root)
	}
	w.Track("p", root)
	// Polled every repoRescan for half an hour: with the wait doubling from
	// repoRescan to maxRepoRescan, that is far fewer looks than 120.
	for range 120 {
		clock = clock.Add(repoRescan)
		w.Poll()
	}
	if most := 1 + 4 + int(30*time.Minute/maxRepoRescan); looks > most {
		t.Fatalf("looked through %d times in half an hour, want at most %d", looks, most)
	}
	git(t, root, "init", "-q", "found")
	clock = clock.Add(maxRepoRescan)
	w.Poll()
	before := looks
	clock = clock.Add(repoRescan)
	w.Poll()
	if looks != before+1 {
		t.Fatalf("with a repository found, not looked through again after repoRescan: %d, %d", before, looks)
	}
}

// A project forgotten while its folder is looked through again is not put
// back once the look ends, and a project tracked while another is being
// added does not take the watcher past maxRefProjects.
func TestRefWatcherKeepsForgottenProjectsAndItsLimit(t *testing.T) {
	t.Parallel()
	root := gittest.MultiRepo(t)
	clock := time.Now()
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
	w.now = func() time.Time { return clock }
	w.Track("p", root)
	w.find = func(root string) []proto.Repo {
		w.Forget("p")
		return files.Repos(root)
	}
	clock = clock.Add(repoRescan)
	w.Poll()
	w.mu.Lock()
	_, back := w.projects["p"]
	w.mu.Unlock()
	if back {
		t.Error("a project forgotten during the look was put back")
	}
	w.Forget("p")

	w.find = func(string) []proto.Repo { return nil }
	for i := range maxRefProjects - 1 {
		w.Track(fmt.Sprint("full", i), t.TempDir())
	}
	w.find = func(string) []proto.Repo {
		w.find = func(string) []proto.Repo { return nil }
		w.Track("during", t.TempDir())
		return nil
	}
	w.Track("last", t.TempDir())
	w.mu.Lock()
	n := len(w.projects)
	w.mu.Unlock()
	if n > maxRefProjects {
		t.Errorf("%d projects tracked, more than %d", n, maxRefProjects)
	}
}
