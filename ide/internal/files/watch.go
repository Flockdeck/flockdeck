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
	// recheckEvery is how often a folder, or an entry of it whose kind has
	// not changed, is asked again whether it leads into the state directory.
	// Asking walks the whole path, so it is not done at every poll.
	recheckEvery = time.Minute
)

// maxWatchedEntries is the most entries of one folder watched one by one,
// as many as a listing shows. A bigger folder, such as node_modules, would
// have every entry looked at once a second: it is watched by its own time
// instead, which moves when an entry is added, removed or renamed, and is
// reported as itself. A test lowers it.
var maxWatchedEntries = maxEntries

// bigFolder is the one key of a folder watched by its own time.
const bigFolder = ""

// isProtected is Protected; a test counts the calls.
var isProtected = Protected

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
	// holders counts the clients watching; with none it is not polled.
	holders int
	// checked is when its folders were last asked about the state directory.
	checked time.Time
}

// Watcher reports changes in the watched folders of watched checkouts.
type Watcher struct {
	notify func(proto.FilesChanged)

	recheck time.Duration

	mu    sync.Mutex
	trees map[proto.CheckoutParams]*watched
}

// NewWatcher returns a watcher that calls notify. Run makes it look.
func NewWatcher(notify func(proto.FilesChanged)) *Watcher {
	return &Watcher{notify: notify, recheck: recheckEvery, trees: map[proto.CheckoutParams]*watched{}}
}

// Watch starts watching a checkout's top folder for a client, until held
// ends. A checkout no client holds is not polled; what changed meanwhile is
// reported when one holds it again. Dirs still lists it.
func (w *Watcher) Watch(c proto.CheckoutParams, dir string, held context.Context) {
	w.mu.Lock()
	t := w.trees[c]
	if t == nil {
		t = &watched{params: c, dir: dir, folders: map[string]map[string]stamp{}, checked: time.Now()}
		w.trees[c] = t
	}
	t.holders++
	w.mu.Unlock()
	context.AfterFunc(held, func() {
		w.mu.Lock()
		t.holders--
		w.mu.Unlock()
	})
	w.Seen(c, "")
}

// Seen adds a folder a client has listed or read a file of, if its checkout is
// being watched. A folder in git's own is not: what changes are reported to
// every client of the checkout, watching devices included, which may not read
// there.
func (w *Watcher) Seen(c proto.CheckoutParams, folder string) {
	if folder == "." {
		folder = ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.trees[c]
	if t == nil || len(t.folders) >= maxWatched || folder != "" && InGit(t.dir, folder) {
		return
	}
	if _, ok := t.folders[folder]; ok {
		return
	}
	if now, ok := snapshot(t.dir, folder, nil); ok {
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

// snapshot reads a folder's entries. Given before, its last snapshot, it asks
// about the state directory only for an entry that is new or of another kind;
// given none, for the folder and all its entries.
func snapshot(dir, folder string, before map[string]stamp) (map[string]stamp, bool) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	// Between full looks, an unchanged folder's links are still followed, but
	// it is not asked again about the state directory.
	var local string
	if before == nil {
		local, err = reach(root, dir, filepath.FromSlash(path.Join(".", folder)))
	} else {
		named := filepath.FromSlash(path.Join(".", folder))
		local, err = follow(root, named, true, false)
		// A folder reached through a link may have been pointed elsewhere
		// since, so it is asked again; a plain folder is not.
		if err == nil && local != named {
			err = refuse(dir, local)
		}
	}
	if err != nil {
		return nil, false
	}
	f, err := root.Open(local)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	self, err := f.Stat()
	if err != nil {
		return nil, false
	}
	own := stamp{mode: self.Mode(), mod: self.ModTime()}
	if old, big := before[bigFolder]; big && len(before) == 1 && old.mode == own.mode && old.mod.Equal(own.mod) {
		return before, true
	}
	all, err := f.ReadDir(-1)
	if err != nil {
		return nil, false
	}
	at := filepath.Join(dir, filepath.FromSlash(folder))
	if before == nil && isProtected(at) {
		return nil, false
	}
	if len(all) > maxWatchedEntries {
		return map[string]stamp{bigFolder: own}, true
	}
	out := make(map[string]stamp, len(all))
	for _, d := range all {
		// Only a folder or a link can be, or lead into, the state directory.
		leads := d.Type()&(fs.ModeDir|fs.ModeSymlink|fs.ModeIrregular) != 0
		old, had := before[d.Name()]
		ask := leads && (!had || old.mode.Type() != d.Type())
		if isGitName(d.Name()) || (ask && isProtected(filepath.Join(at, d.Name()))) {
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
		if t.holders == 0 {
			continue
		}
		recheck := time.Since(t.checked) >= w.recheck
		if recheck {
			t.checked = time.Now()
		}
		var changed []string
		for folder, before := range t.folders {
			last := before
			if recheck {
				last = nil
			}
			now, ok := snapshot(t.dir, folder, last)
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
				if now, ok := snapshot(t.dir, "", nil); ok {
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
