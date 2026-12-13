package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A project folder that holds several repositories, worked on from opening it
// to removing a worktree set, through the host as a window drives it. The
// folder has api and web at the top, libs/shared one folder down, a clone
// nested inside web, folders that are not repositories (docs, and libs
// itself), and repositories that are not the project's own (node_modules/dep,
// .cache/clone).
func TestAFolderOfRepositoriesWorksFromOpeningToRemovingASet(t *testing.T) {
	if testing.Short() {
		t.Skip("drives a host through a whole multi-repository flow")
	}
	freshState(t)
	buildOnPath(t, map[string]string{"./testdata/fakeclaude": "claude"})
	reply := filepath.Join(t.TempDir(), "spawned")
	t.Setenv("SPAWN_REPLY", reply)
	t.Setenv("SPAWN_ARGS", `{"task":"log in","worktree":"login","repos":["web","api"]}`)
	root := gittest.MultiRepo(t)
	put := func(rel, text string) { mustWrite(t, filepath.Join(root, filepath.FromSlash(rel)), text) }
	put("api/main.go", "package main // needle in api\n")
	put("web/app.ts", "// needle in web\n")
	put("libs/shared/lib.go", "package shared // needle in shared\n")
	put("docs/guide.md", "needle in docs, which is no repository\n")
	put("api/out/run.log", "needle in what api ignores\n")
	put("node_modules/dep/index.js", "// needle in a dependency\n")
	for _, r := range []string{"api", "web", "libs/shared"} {
		dir := filepath.Join(root, filepath.FromSlash(r))
		gittest.Run(t, dir, "add", "-A")
		gittest.Run(t, dir, "commit", "-q", "-m", "code")
	}
	// A clone inside web is web's to show, not a repository of the project.
	nested := filepath.Join(root, "web", "vendor", "ui")
	mustWrite(t, filepath.Join(nested, "ui.ts"), "// ui\n")
	gittest.Run(t, nested, "init", "-q", "--initial-branch=main")

	h := serveHere(t)
	c := h.dial(t)
	defer c.close()
	c.keepStreams()
	project := c.open(t, root)
	in := func(repo string) proto.CheckoutParams {
		return proto.CheckoutParams{ProjectID: project.ProjectID, Repo: repo}
	}

	t.Run("opening it lists its repositories", func(t *testing.T) {
		var list proto.RepoList
		c.call(t, "vcs.repos", proto.ProjectParams{ProjectID: project.ProjectID}, &list)
		var got []string
		for _, r := range list.Repos {
			got = append(got, r.Path)
			if r.Branch != "main" {
				t.Errorf("%s is on %q, want main", r.Path, r.Branch)
			}
		}
		if want := []string{"api", "libs/shared", "web"}; !slices.Equal(got, want) {
			t.Errorf("repositories %v, want %v", got, want)
		}
	})

	t.Run("the file tree shows the folder and each repository", func(t *testing.T) {
		names := func(at proto.CheckoutParams, path string) []string {
			var tree proto.TreeResult
			c.call(t, "files.tree", proto.PathParams{CheckoutParams: at, Path: path}, &tree)
			var out []string
			for _, e := range tree.Entries {
				out = append(out, e.Name)
			}
			return out
		}
		top := names(project, "")
		for _, want := range []string{"api", "web", "libs", "docs", "notes.md"} {
			if !slices.Contains(top, want) {
				t.Errorf("the project folder lists %v, without %s", top, want)
			}
		}
		if got := names(project, "libs"); !slices.Contains(got, "shared") {
			t.Errorf("libs lists %v", got)
		}
		if got := names(in("api"), ""); !slices.Contains(got, "main.go") {
			t.Errorf("api lists %v", got)
		}
	})

	t.Run("search and the file names cover every repository and nothing ignored", func(t *testing.T) {
		var res proto.StreamResult
		c.call(t, "files.search", proto.SearchParams{CheckoutParams: project, Query: "needle"}, &res)
		var hits []string
		lines := bufio.NewScanner(bytes.NewReader(c.stream(t, res.Stream)))
		for lines.Scan() {
			var hit proto.SearchHit
			if err := json.Unmarshal(lines.Bytes(), &hit); err != nil {
				t.Fatalf("%q: %v", lines.Text(), err)
			}
			hits = append(hits, hit.Path)
		}
		slices.Sort(hits)
		if want := []string{"api/main.go", "docs/guide.md", "libs/shared/lib.go", "web/app.ts"}; !slices.Equal(hits, want) {
			t.Errorf("found in %v, want %v", hits, want)
		}
		var names proto.NamesResult
		c.call(t, "files.names", project, &names)
		for _, want := range []string{"api/main.go", "libs/shared/lib.go", "web/app.ts", "docs/guide.md", "notes.md"} {
			if !slices.Contains(names.Paths, want) {
				t.Errorf("file names lack %s", want)
			}
		}
		for _, p := range names.Paths {
			if strings.Contains(p, "/out/") || strings.HasPrefix(p, "node_modules/") {
				t.Errorf("file names hold %s, which is ignored", p)
			}
		}
	})

	t.Run("each repository commits on its own", func(t *testing.T) {
		put("api/main.go", "package main // needle in api, changed\n")
		put("libs/shared/new.go", "package shared\n")
		for _, r := range []struct{ repo, path string }{{"api", "main.go"}, {"libs/shared", "new.go"}} {
			var st proto.StatusResult
			c.call(t, "vcs.status", in(r.repo), &st)
			if len(st.Changes) != 1 || st.Changes[0].Path != r.path {
				t.Fatalf("%s changes %+v, want %s alone", r.repo, st.Changes, r.path)
			}
			paths := proto.PathsParams{CheckoutParams: in(r.repo), Paths: []string{r.path}}
			c.call(t, "vcs.stage", paths, nil)
			var done proto.CommitResult
			c.call(t, "vcs.commit", proto.CommitParams{PathsParams: paths, Message: "change " + r.repo}, &done)
			var log proto.LogResult
			c.call(t, "vcs.log", proto.LogParams{CheckoutParams: in(r.repo), Limit: 5}, &log)
			if len(log.Commits) == 0 || log.Commits[0].Subject != "change "+r.repo {
				t.Errorf("%s log %+v", r.repo, log.Commits)
			}
		}
		var web proto.StatusResult
		c.call(t, "vcs.status", in("web"), &web)
		for _, ch := range web.Changes {
			if !strings.HasPrefix(ch.Path, "vendor/") {
				t.Errorf("web has a change it was not given: %+v", ch)
			}
		}
		var branches proto.BranchList
		c.call(t, "vcs.branches", proto.RepoParams{ProjectID: project.ProjectID, Repo: "libs/shared"}, &branches)
		if branches.Current != "main" {
			t.Errorf("libs/shared branches %+v", branches)
		}
	})

	var session proto.Session
	t.Run("a session starts in a worktree set", func(t *testing.T) {
		c.call(t, "sessions.start", proto.SessionStartParams{
			CheckoutParams: project, NewBranch: "feature", Repos: []string{"api", "libs/shared"}, Cols: 100, Rows: 30, StartAnyway: true,
		}, &session)
		want := []string{filepath.Join(session.Checkout, "api"), filepath.Join(session.Checkout, "libs", "shared")}
		if !slices.Equal(session.Worktrees, want) {
			t.Fatalf("worktrees %v, want %v", session.Worktrees, want)
		}
		for i, r := range []string{"api", "libs/shared"} {
			var list proto.WorktreeList
			c.call(t, "vcs.worktrees.list", proto.RepoParams{ProjectID: project.ProjectID, Repo: r}, &list)
			if !slices.ContainsFunc(list.Worktrees, func(w proto.Worktree) bool {
				return samePath(w.Path, want[i]) && w.Branch == "feature"
			}) {
				t.Errorf("%s worktrees %+v, without %s on feature", r, list.Worktrees, want[i])
			}
		}
	})
	if session.ID == "" {
		t.FailNow()
	}

	// What the session did in each repository of its set.
	for i, r := range []string{"api", "libs/shared"} {
		dir := session.Worktrees[i]
		mustWrite(t, filepath.Join(dir, "feature.txt"), "the feature in "+r+"\n")
		gittest.Run(t, dir, "add", "-A")
		gittest.Run(t, dir, "commit", "-q", "-m", "feature in "+r)
	}

	t.Run("each repository of the set is reviewed and merged on its own", func(t *testing.T) {
		for i, r := range []string{"api", "libs/shared"} {
			at := proto.CheckoutParams{ProjectID: project.ProjectID, Repo: r, Checkout: session.Worktrees[i]}
			var summary proto.BranchSummary
			c.call(t, "vcs.branchSummary", at, &summary)
			var m proto.MergeState
			c.call(t, "vcs.mergePreview", proto.MergePreviewParams{CheckoutParams: at}, &m)
			if m.Branch != "feature" || m.Into != "main" || m.Commits != 1 || m.Blocked != "" {
				t.Fatalf("%s merge preview %+v", r, m)
			}
			if len(m.DiffFiles) != 1 || m.DiffFiles[0].Path != "feature.txt" {
				t.Errorf("%s reviews %+v, want feature.txt alone", r, m.DiffFiles)
			}
			c.call(t, "vcs.merge", proto.MergeParams{CheckoutParams: at, Commit: m.Commit, IntoCommit: m.IntoCommit}, nil)
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(r), "feature.txt")); err != nil {
				t.Errorf("%s's own folder has not the merged file: %v", r, err)
			}
		}
		if _, err := os.Stat(filepath.Join(root, "web", "feature.txt")); err == nil {
			t.Error("web, not in the set, was given the feature")
		}
	})

	t.Run("removing the set takes away its worktrees, branches and folder", func(t *testing.T) {
		c.call(t, "sessions.end", proto.IDParams{ID: session.ID}, nil)
		for i, r := range []string{"api", "libs/shared"} {
			c.call(t, "vcs.worktrees.remove", proto.WorktreeRemoveParams{
				RepoParams: proto.RepoParams{ProjectID: project.ProjectID, Repo: r}, Path: session.Worktrees[i], DeleteBranch: true,
			}, nil)
			var branches proto.BranchList
			c.call(t, "vcs.branches", proto.RepoParams{ProjectID: project.ProjectID, Repo: r}, &branches)
			if slices.Contains(branches.Branches, "feature") {
				t.Errorf("%s keeps the feature branch: %v", r, branches.Branches)
			}
		}
		if _, err := os.Stat(session.Checkout); !os.IsNotExist(err) {
			left, _ := os.ReadDir(session.Checkout)
			t.Errorf("the set's folder %s is left behind (%v), holding %d entries", session.Checkout, err, len(left))
		}
	})

	t.Run("a helper asked for in several repositories gets a set, merged and removed per repository", func(t *testing.T) {
		c.call(t, "team.setSpawnAsk", proto.SpawnAskParams{ProjectID: project.ProjectID, Ask: false}, nil)
		var roles proto.RoleList
		c.call(t, "team.roles.list", proto.Empty{}, &roles)
		i := slices.IndexFunc(roles.Roles, func(r proto.AgentRole) bool { return r.MaySpawn })
		if i < 0 {
			t.Fatalf("no role may start helpers: %+v", roles.Roles)
		}
		var lead proto.Session
		c.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: project, RoleID: roles.Roles[i].ID, Cols: 100, Rows: 30, StartAnyway: true}, &lead)
		var said []byte
		for end := time.Now().Add(time.Minute); len(said) == 0 && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			said, _ = os.ReadFile(reply)
		}
		if !strings.Contains(string(said), "Started helper") {
			t.Fatalf("the lead's spawn was answered %q", said)
		}
		var team proto.TeamState
		c.call(t, "team.tree", proto.Empty{}, &team)
		if len(team.Helpers) != 1 {
			t.Fatalf("helpers %+v", team.Helpers)
		}
		helper := team.Helpers[0]
		var list proto.SessionList
		c.call(t, "sessions.list", proto.Empty{}, &list)
		k := slices.IndexFunc(list.Sessions, func(s proto.Session) bool { return s.ID == helper.SessionID })
		if k < 0 {
			t.Fatalf("the helper %s is not among the sessions", helper.SessionID)
		}
		hs := list.Sessions[k]
		want := []string{filepath.Join(hs.Checkout, "api"), filepath.Join(hs.Checkout, "web")}
		if !slices.Equal(helper.Worktrees, want) || !slices.Equal(hs.Worktrees, want) {
			t.Fatalf("the helper's worktrees: team %v, session %v; want %v", helper.Worktrees, hs.Worktrees, want)
		}
		for i, r := range []string{"api", "web"} {
			dir := want[i]
			mustWrite(t, filepath.Join(dir, "login.txt"), "log in, in "+r+"\n")
			gittest.Run(t, dir, "add", "login.txt")
			gittest.Run(t, dir, "commit", "-q", "-m", "log in, in "+r)
			at := proto.CheckoutParams{ProjectID: project.ProjectID, Repo: r, Checkout: dir}
			var m proto.MergeState
			c.call(t, "vcs.mergePreview", proto.MergePreviewParams{CheckoutParams: at}, &m)
			if m.Branch != "login" || m.Commits != 1 || len(m.DiffFiles) != 1 {
				t.Fatalf("%s: the helper's merge preview %+v", r, m)
			}
			c.call(t, "vcs.merge", proto.MergeParams{CheckoutParams: at, Commit: m.Commit, IntoCommit: m.IntoCommit}, nil)
		}
		for _, id := range []string{helper.SessionID, lead.ID} {
			c.call(t, "sessions.end", proto.IDParams{ID: id}, nil)
		}
		for i, r := range []string{"api", "web"} {
			c.call(t, "vcs.worktrees.remove", proto.WorktreeRemoveParams{
				RepoParams: proto.RepoParams{ProjectID: project.ProjectID, Repo: r}, Path: want[i], DeleteBranch: true,
			}, nil)
		}
		if _, err := os.Stat(hs.Checkout); !os.IsNotExist(err) {
			t.Errorf("the helper's set folder %s is left behind: %v", hs.Checkout, err)
		}
	})
}

// samePath reports whether two paths name one folder, as git and the host
// may spell it differently on Windows, and a process's working folder is the
// one a symbolic link leads to (on macOS, /private/var for /var).
func samePath(a, b string) bool {
	resolved := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return strings.EqualFold(resolved(a), resolved(b))
}
