package vcs

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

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
)

type refStamp struct {
	size int64
	mod  time.Time
}

type refTree struct {
	common string
	files  map[string]refStamp
}

// RefWatcher reports a project whose branches or checked-out commits changed.
type RefWatcher struct {
	notify func(projectID string)
	// live, when set, says whether a project is still open. One that is not
	// is no longer watched.
	live func(projectID string) bool

	mu       sync.Mutex
	projects map[string]*refTree
}

// NewRefWatcher returns a watcher that calls notify. Run makes it look.
func NewRefWatcher(notify func(projectID string)) *RefWatcher {
	return &RefWatcher{notify: notify, projects: map[string]*refTree{}}
}

// Track starts watching the repository of the project folder root. A project
// already tracked, or one that is not a git folder, is left as it is.
func (w *RefWatcher) Track(projectID, root string) {
	w.mu.Lock()
	_, have := w.projects[projectID]
	full := len(w.projects) >= maxRefProjects
	w.mu.Unlock()
	if have || full {
		return
	}
	common, err := gitx.CommonDir(root)
	if err != nil {
		return
	}
	files := refFiles(common)
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, have := w.projects[projectID]; !have {
		w.projects[projectID] = &refTree{common: common, files: files}
	}
}

// Forget stops watching a project.
func (w *RefWatcher) Forget(projectID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.projects, projectID)
}

// Poll looks once and reports each project that changed.
func (w *RefWatcher) Poll() {
	if w.live != nil {
		w.mu.Lock()
		ids := make([]string, 0, len(w.projects))
		for id := range w.projects {
			ids = append(ids, id)
		}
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
	trees := maps.Clone(w.projects)
	w.mu.Unlock()
	var changed []string
	for id, t := range trees {
		now := refFiles(t.common)
		w.mu.Lock()
		still := w.projects[id] == t
		if still {
			if !sameRefs(t.files, now) {
				changed = append(changed, id)
			}
			t.files = now
		}
		w.mu.Unlock()
	}
	for _, id := range changed {
		w.notify(id)
	}
}

// Run polls until ctx ends.
func (w *RefWatcher) Run(ctx context.Context) {
	for {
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
