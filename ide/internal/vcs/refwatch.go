package vcs

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/hostwait"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// The file watcher skips .git, and the vcs methods report only what the IDE
// did itself. A commit made in a terminal, or by a tool, moves a branch without
// either knowing: the Worktrees list would keep saying "merged". RefWatcher
// looks at the files git keeps its branches in, and says when they change.

const (
	refPollEvery = 2 * time.Second
	// maxRefFiles bounds the files read for one project each poll.
	maxRefFiles = 2000
	// maxRefProjects bounds the projects watched.
	maxRefProjects = 64
	// repoRescan is how often a project folder is looked through again for
	// repositories that came or went.
	repoRescan = hostwait.Long
	// maxRepoRescan is the longest a project folder in which no repository
	// was found waits to be looked through again: the wait doubles from
	// repoRescan each time nothing is found.
	maxRepoRescan = 4 * time.Minute
)

type refStamp struct {
	size int64
	mod  time.Time
}

type refTree struct {
	common string
	files  map[string]refStamp
}

// refProject is a project's repositories and the ref files of each, by the
// repository's path in the project folder.
type refProject struct {
	root  string
	repos []proto.Repo
	found time.Time // when repos was last looked for
	// wait is how long Poll leaves the folder before looking again.
	wait  time.Duration
	trees map[string]*refTree
}

// due says whether the project folder is to be looked through again for
// repositories that came or went. A folder that is a repository itself is
// that one only, and is not looked through again while the repository is
// there: for it, looking runs git twice.
func (x *refProject) due(now time.Time) bool {
	if x.stillOneRepo() {
		return false
	}
	return now.Sub(x.found) >= repoRescan
}

// pollDue is due for Poll, which looks through a folder in which no
// repository was found less and less often, up to maxRepoRescan apart. A
// request (Track) still looks every repoRescan.
func (x *refProject) pollDue(now time.Time) bool {
	return x.due(now) && now.Sub(x.found) >= x.wait
}

// nextWait is how long Poll waits before looking through a folder again
// after finding repos there, when it waited was before.
func nextWait(repos []proto.Repo, was time.Duration) time.Duration {
	if len(repos) > 0 {
		return repoRescan
	}
	return min(max(was, repoRescan)*2, maxRepoRescan)
}

// stillOneRepo says whether the project is one repository and that
// repository is still there.
func (x *refProject) stillOneRepo() bool {
	if len(x.repos) != 1 || x.repos[0].Path != "" || x.trees[""] == nil {
		return false
	}
	_, err := os.Stat(filepath.Join(x.trees[""].common, "HEAD"))
	return err == nil
}

// RefWatcher reports a repository whose branches or checked-out commits
// changed, and a project whose set of repositories, or the branch one of
// them has checked out, changed.
type RefWatcher struct {
	notify      func(proto.CheckoutParams)
	notifyRepos func(projectID string)
	// live, when set, says whether a project is still open. One that is not
	// is no longer watched.
	live func(projectID string) bool
	// connected, when set, is closed while a window is open. What moved is
	// only told to windows, so with none Run waits, and the first poll after
	// tells what moved meanwhile.
	connected func() <-chan struct{}
	now       func() time.Time
	// find lists the repositories of a project folder: files.Repos.
	find func(root string) []proto.Repo

	mu       sync.Mutex
	projects map[string]*refProject
}

// NewRefWatcher returns a watcher that calls notify for a repository whose
// refs moved and repos for a project whose repositories came or went. Run
// makes it look.
func NewRefWatcher(notify func(proto.CheckoutParams), repos func(projectID string)) *RefWatcher {
	return &RefWatcher{notify: notify, notifyRepos: repos, now: time.Now, find: files.Repos, projects: map[string]*refProject{}}
}

// Track starts watching the repositories of the project folder root, and
// returns them. A project already tracked has its repositories looked for
// again once repoRescan has passed.
func (w *RefWatcher) Track(projectID, root string) []proto.Repo {
	w.mu.Lock()
	x, have := w.projects[projectID]
	full := len(w.projects) >= maxRefProjects
	if have && x.root == root && !x.due(w.now()) {
		repos := slices.Clone(x.repos)
		w.mu.Unlock()
		return repos
	}
	w.mu.Unlock()
	repos := w.find(root)
	if !have && full {
		return repos
	}
	w.update(projectID, root, repos, x)
	return repos
}

// update puts repos in place as projectID's, keeping the ref files of each
// repository it already had, and returns the project as it is now and
// whether the set changed. old is the project as the caller found it before
// reading repos, nil for one not tracked. It returns nil for a project
// forgotten since, or a new one past maxRefProjects.
func (w *RefWatcher) update(projectID, root string, repos []proto.Repo, old *refProject) (*refProject, bool) {
	trees := map[string]*refTree{}
	for _, r := range repos {
		if old != nil && old.root == root && old.trees[r.Path] != nil {
			trees[r.Path] = old.trees[r.Path]
			continue
		}
		common, err := commonDir(filepath.Join(root, filepath.FromSlash(r.Path)))
		if err != nil {
			continue
		}
		trees[r.Path] = &refTree{common: common, files: refFiles(common)}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	// The lock was let go while the repositories were read: a project
	// forgotten meanwhile stays forgotten, and one added meanwhile counts
	// against the limit.
	if _, tracked := w.projects[projectID]; !tracked && (old != nil || len(w.projects) >= maxRefProjects) {
		return nil, false
	}
	was := time.Duration(0)
	if old != nil && len(old.repos) == 0 {
		was = old.wait
	}
	x := &refProject{root: root, repos: repos, found: w.now(), wait: nextWait(repos, was), trees: trees}
	w.projects[projectID] = x
	return x, old != nil && !slices.EqualFunc(old.repos, repos, func(a, b proto.Repo) bool { return a.Path == b.Path })
}

// commonDir is where the repository at dir keeps its branches. A repository
// of a folder of them has a .git folder of its own, which is that place, and
// is read without git: opening a folder of 30 repositories ran git 30 times
// for it, one after another. Anything else, such as a folder inside a
// repository or a linked worktree, is asked of git.
func commonDir(dir string) (string, error) {
	g := filepath.Join(dir, ".git")
	if fi, err := os.Lstat(g); err == nil && fi.IsDir() {
		if _, err := os.Lstat(filepath.Join(g, "commondir")); errors.Is(err, fs.ErrNotExist) {
			// Spelled as git spells it, with its links resolved.
			if real, err := filepath.EvalSymlinks(g); err == nil {
				g = real
			}
			return filepath.Clean(g), nil
		}
	}
	return gitx.CommonDir(dir)
}

// Forget stops watching a project.
func (w *RefWatcher) Forget(projectID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.projects, projectID)
}

// Poll looks once and reports each repository that changed, and each project
// whose repositories came or went.
func (w *RefWatcher) Poll() {
	if w.live != nil {
		w.mu.Lock()
		ids := slices.Collect(maps.Keys(w.projects))
		w.mu.Unlock()
		for _, id := range ids {
			if !w.live(id) {
				w.Forget(id)
			}
		}
	}
	// The files are read with the lock released, so that Track, which every
	// list of worktrees calls, does not wait for them.
	w.mu.Lock()
	projects := maps.Clone(w.projects)
	w.mu.Unlock()
	var moved []proto.CheckoutParams
	var regrouped []string
	for id, x := range projects {
		if x.pollDue(w.now()) {
			var changed bool
			if x, changed = w.update(id, x.root, w.find(x.root), x); changed {
				regrouped = append(regrouped, id)
			}
			if x == nil {
				continue // forgotten while it was looked through
			}
		}
		// The repositories the project has now: one that went is reported
		// by vcs.repos alone.
		switched := false
		for repo, t := range x.trees {
			now := refFiles(t.common)
			w.mu.Lock()
			same := sameRefs(t.files, now)
			t.files = now
			w.mu.Unlock()
			if same {
				continue
			}
			moved = append(moved, changedRepo(id, x.root, repo))
			if w.rebranch(x, repo) {
				switched = true
			}
		}
		if switched && !slices.Contains(regrouped, id) {
			regrouped = append(regrouped, id)
		}
	}
	for _, id := range regrouped {
		w.notifyRepos(id)
	}
	for _, r := range moved {
		w.notify(r)
	}
}

// rebranch reads again the branch of repository repo of project x, whose
// refs moved, from its HEAD file, and says whether it is another one now.
func (w *RefWatcher) rebranch(x *refProject, repo string) bool {
	branch := files.HeadBranch(filepath.Join(x.root, filepath.FromSlash(repo)))
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.IndexFunc(x.repos, func(r proto.Repo) bool { return r.Path == repo })
	if i < 0 || x.repos[i].Branch == branch {
		return false
	}
	// Copied, as Track hands out clones of the list it replaces.
	x.repos = slices.Clone(x.repos)
	x.repos[i].Branch = branch
	return true
}

// changedRepo is what vcs.changed says for repository repo of the project
// folder root: a repository inside it is named by its folder too, as clients
// name it.
func changedRepo(projectID, root, repo string) proto.CheckoutParams {
	c := proto.CheckoutParams{ProjectID: projectID, Repo: repo}
	if repo != "" {
		c.Checkout = filepath.Join(root, filepath.FromSlash(repo))
	}
	return c
}

// Run polls until ctx ends.
func (w *RefWatcher) Run(ctx context.Context) {
	for {
		if w.connected != nil {
			select {
			case <-ctx.Done():
				return
			case <-w.connected():
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(refPollEvery):
		}
		w.Poll()
	}
}

// refFiles stamps what says where each branch and each working tree is: HEAD,
// packed-refs, refs/heads and every linked tree's HEAD. A repository that keeps
// its refs in reftable (git 2.45 and later) has them all in reftable/, whose
// tables.list changes with every update.
func refFiles(common string) map[string]refStamp {
	out := map[string]refStamp{}
	add := func(path string) {
		if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
			out[path] = refStamp{fi.Size(), fi.ModTime()}
		}
	}
	add(filepath.Join(common, "HEAD"))
	add(filepath.Join(common, "packed-refs"))
	_ = filepath.WalkDir(filepath.Join(common, "refs", "heads"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= maxRefFiles {
			return filepath.SkipDir
		}
		// The entry's own information, which Windows gives with the
		// listing: a Stat of each of 500 branches took 27 ms a project.
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				out[path] = refStamp{fi.Size(), fi.ModTime()}
			}
		}
		return nil
	})
	add(filepath.Join(common, "reftable", "tables.list"))
	if trees, err := os.ReadDir(filepath.Join(common, "worktrees")); err == nil {
		for _, d := range trees {
			if d.IsDir() && len(out) < maxRefFiles {
				add(filepath.Join(common, "worktrees", d.Name(), "HEAD"))
			}
		}
	}
	return out
}

func sameRefs(a, b map[string]refStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for k, s := range a {
		if t, ok := b[k]; !ok || t.size != s.size || !t.mod.Equal(s.mod) {
			return false
		}
	}
	return true
}
