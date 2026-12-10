package files

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// The watcher polls the folders a client has looked at. A native watch holds a
// handle on each folder, which on Windows stops other programs, git included,
// renaming a folder above it.

const (
	pollEvery  = time.Second
	maxWatched = 500 // folders of one checkout
	maxChanged = 500 // paths in one event
	// goneAfter is how many polls in a row a checkout's folder must be missing
	// before it is no longer watched. A worktree removed and made again at the
	// same path, or a folder moved away for a moment, is watched on.
	goneAfter = 5
)

type stamp struct {
	size int64
	mod  time.Time
	mode fs.FileMode
}

type watched struct {
	params proto.CheckoutParams
	dir    string
	// folders maps a checkout-relative folder to its entries when last seen.
	folders map[string]map[string]stamp
	// missing counts the polls in a row that found dir gone.
	missing int
}

// Watcher reports changes in the watched folders of watched checkouts.
type Watcher struct {
	notify func(proto.FilesChanged)

	mu    sync.Mutex
	trees map[proto.CheckoutParams]*watched
}

// NewWatcher returns a watcher that calls notify. Run makes it look.
func NewWatcher(notify func(proto.FilesChanged)) *Watcher {
	return &Watcher{notify: notify, trees: map[proto.CheckoutParams]*watched{}}
}

// Watch starts watching a checkout's top folder.
func (w *Watcher) Watch(c proto.CheckoutParams, dir string) {
	w.mu.Lock()
	if w.trees[c] == nil {
		w.trees[c] = &watched{params: c, dir: dir, folders: map[string]map[string]stamp{}}
	}
	w.mu.Unlock()
	w.Seen(c, "")
}

// Seen adds a folder a client has listed or read a file of, if its checkout is
// being watched.
func (w *Watcher) Seen(c proto.CheckoutParams, folder string) {
	if folder == "." {
		folder = ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.trees[c]
	if t == nil || len(t.folders) >= maxWatched {
		return
	}
	if _, ok := t.folders[folder]; ok {
		return
	}
	if now, ok := snapshot(t.dir, folder); ok {
		t.folders[folder] = now
	}
}

// Dirs returns the folders of the checkouts being watched.
func (w *Watcher) Dirs() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, t := range w.trees {
		if !slices.Contains(out, t.dir) {
			out = append(out, t.dir)
		}
	}
	return out
}

// Forget stops watching every checkout of a project.
func (w *Watcher) Forget(projectID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for c := range w.trees {
		if c.ProjectID == projectID {
			delete(w.trees, c)
		}
	}
}

func snapshot(dir, folder string) (map[string]stamp, bool) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	local, err := reach(root, dir, filepath.FromSlash(path.Join(".", folder)))
	if err != nil {
		return nil, false
	}
	f, err := root.Open(local)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	all, err := f.ReadDir(-1)
	if err != nil {
		return nil, false
	}
	at := filepath.Join(dir, filepath.FromSlash(folder))
	if Protected(at) {
		return nil, false
	}
	out := make(map[string]stamp, len(all))
	for _, d := range all {
		// Only a folder or a link can be, or lead into, the state directory.
		leads := d.Type()&(fs.ModeDir|fs.ModeSymlink|fs.ModeIrregular) != 0
		if isGitName(d.Name()) || (leads && Protected(filepath.Join(at, d.Name()))) {
			continue
		}
		fi, err := d.Info()
		if err != nil {
			continue
		}
		s := stamp{mode: fi.Mode()}
		// A folder's time moves with its contents, which its own watch reports.
		if !fi.IsDir() {
			s.size, s.mod = fi.Size(), fi.ModTime()
		}
		out[d.Name()] = s
	}
	return out, true
}

// Poll looks once and reports what changed.
func (w *Watcher) Poll() {
	w.mu.Lock()
	var events []proto.FilesChanged
	for key, t := range w.trees {
		var changed []string
		for folder, before := range t.folders {
			now, ok := snapshot(t.dir, folder)
			if !ok {
				delete(t.folders, folder)
				changed = append(changed, folder)
				continue
			}
			for name, s := range now {
				if old, had := before[name]; !had || old.size != s.size || old.mode != s.mode || !old.mod.Equal(s.mod) {
					changed = append(changed, path.Join(folder, name))
				}
			}
			for name := range before {
				if _, still := now[name]; !still {
					changed = append(changed, path.Join(folder, name))
				}
			}
			t.folders[folder] = now
		}
		if len(changed) > 0 {
			slices.Sort(changed)
			events = append(events, proto.FilesChanged{CheckoutParams: t.params, Paths: changed[:min(len(changed), maxChanged)]})
		}
		// A checkout whose folder stays gone, such as a removed worktree, is
		// no longer watched; files.watch starts it again. One that comes back
		// is watched from its top folder again, which says it changed.
		if _, err := os.Stat(t.dir); errors.Is(err, fs.ErrNotExist) {
			if t.missing++; t.missing >= goneAfter {
				delete(w.trees, key)
			}
		} else if t.missing > 0 {
			t.missing = 0
			if _, ok := t.folders[""]; !ok {
				if now, ok := snapshot(t.dir, ""); ok {
					t.folders[""] = now
					events = append(events, proto.FilesChanged{CheckoutParams: t.params, Paths: []string{""}})
				}
			}
		}
	}
	w.mu.Unlock()
	for _, e := range events {
		w.notify(e)
	}
}

// Run polls until ctx ends. A slow disk is polled less often, so that looking
// takes at most a tenth of the time.
func (w *Watcher) Run(ctx context.Context) {
	wait := pollEvery
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		start := time.Now()
		w.Poll()
		wait = max(pollEvery, 10*time.Since(start))
	}
}
