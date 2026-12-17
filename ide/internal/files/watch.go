package files

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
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
	// holders are the clients watching, by the context that ends with each,
	// with what stops waiting for that end. With none it is not polled.
	holders map[context.Context]func() bool
	// checked is when its folders were last asked about the state directory.
	checked time.Time
}

// Watcher reports changes in the watched folders of watched checkouts.
type Watcher struct {
	notify func(proto.FilesChanged)
	// also are told what notify is, as the language servers are.
	alsoMu sync.Mutex
	also   []func(proto.FilesChanged)

	recheck time.Duration

	// polling is held for a whole poll, so that two never overlap. mu is
	// held only to read and change trees, never while a folder is read: a
	// poll of 400 folders took 112 ms, and every listing and read waited on
	// it in Seen.
	polling sync.Mutex
	mu      sync.Mutex
	trees   map[proto.CheckoutParams]*watched
	// held wakes Run when a client holds a checkout. With none held there is
	// nothing to poll, and Run sleeps until then rather than every second.
	held chan struct{}
	// watching is closed while trees has a checkout, held or not (see
	// Watching).
	watching chan struct{}

	// now and after are Run's clock; a test gives it its own.
	now   func() time.Time
	after func(time.Duration) <-chan time.Time
}

// NewWatcher returns a watcher that calls notify. Run makes it look.
func NewWatcher(notify func(proto.FilesChanged)) *Watcher {
	return &Watcher{notify: notify, recheck: recheckEvery, trees: map[proto.CheckoutParams]*watched{}, held: make(chan struct{}, 1), watching: make(chan struct{}), now: time.Now, after: time.After}
}

// Watch starts watching a checkout's top folder for a client, until held
// ends. A checkout no client holds is not polled; what changed meanwhile is
// reported when one holds it again. Dirs still lists it.
func (w *Watcher) Watch(c proto.CheckoutParams, dir string, held context.Context) {
	w.mu.Lock()
	t := w.trees[c]
	if t == nil {
		t = &watched{params: c, dir: dir, folders: map[string]map[string]stamp{}, holders: map[context.Context]func() bool{}, checked: time.Now()}
		if len(w.trees) == 0 {
			close(w.watching)
		}
		w.trees[c] = t
	}
	// A window asks again each time it shows the checkout, and holds it once
	// until it goes: counted each time, a window open for days held more each
	// day, and waited on its end once for each.
	if _, had := t.holders[held]; !had {
		t.holders[held] = context.AfterFunc(held, func() {
			defer guard.Recover("letting a window's hold on a checkout go")
			w.mu.Lock()
			delete(t.holders, held)
			w.mu.Unlock()
		})
	}
	w.mu.Unlock()
	select {
	case w.held <- struct{}{}:
	default:
	}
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
	t := w.trees[c]
	if t == nil || len(t.folders) >= maxWatched {
		w.mu.Unlock()
		return
	}
	_, had := t.folders[folder]
	dir := t.dir
	w.mu.Unlock()
	if had || folder != "" && InGit(dir, folder) {
		return
	}
	now, ok := snapshot(dir, folder, nil)
	if !ok {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, had := t.folders[folder]; !had && w.trees[c] == t && len(t.folders) < maxWatched {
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
			w.drop(c)
		}
	}
}

// Watching is closed while Dirs lists a checkout, so that what goes through
// them can wait on it, and wake for nothing, while there is none.
func (w *Watcher) Watching() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.watching
}

// drop stops watching checkout c, and waiting for the end of the clients that
// held it; with the last one gone, Watching opens again. w.mu is held.
func (w *Watcher) drop(c proto.CheckoutParams) {
	if t := w.trees[c]; t != nil {
		for _, stop := range t.holders {
			stop()
		}
		clear(t.holders)
		delete(w.trees, c)
		if len(w.trees) == 0 {
			w.watching = make(chan struct{})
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
	return snapshotIn(root, dir, folder, before)
}

// snapshotIn is snapshot with dir already opened as root, which a poll does
// once for all the folders of a checkout.
func snapshotIn(root *os.Root, dir, folder string, before map[string]stamp) (map[string]stamp, bool) {
	var err error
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
		out[shown(d.Name())] = s
	}
	return out, true
}

// Poll looks once and reports what changed.
func (w *Watcher) Poll() {
	w.polling.Lock()
	defer w.polling.Unlock()
	var events []proto.FilesChanged
	for _, l := range w.looks() {
		l.read()
		if e, ok := w.apply(l); ok {
			events = append(events, e)
		}
	}
	w.alsoMu.Lock()
	also := slices.Clone(w.also)
	w.alsoMu.Unlock()
	for _, e := range events {
		w.notify(e)
		for _, f := range also {
			f(e)
		}
	}
}

// Also has f told each change the watcher reports, after the clients.
func (w *Watcher) Also(f func(proto.FilesChanged)) {
	w.alsoMu.Lock()
	defer w.alsoMu.Unlock()
	w.also = append(w.also, f)
}

// look is one poll of one checkout: what its folders were, read under the
// lock, and what they are, read without it.
type look struct {
	key     proto.CheckoutParams
	t       *watched
	dir     string
	recheck bool
	// back says the checkout was found missing before, so its top folder
	// is read again should it be back.
	back   bool
	before map[string]map[string]stamp
	now    map[string]map[string]stamp
	gone   bool
}

// looks lists the checkouts a client holds, with their folders as last seen.
func (w *Watcher) looks() []*look {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*look
	for key, t := range w.trees {
		if len(t.holders) == 0 {
			continue
		}
		l := &look{key: key, t: t, dir: t.dir, recheck: time.Since(t.checked) >= w.recheck, back: t.missing > 0, before: maps.Clone(t.folders)}
		if l.recheck {
			t.checked = time.Now()
		}
		out = append(out, l)
	}
	return out
}

// read looks at the folders of the checkout, opened once.
func (l *look) read() {
	l.now = map[string]map[string]stamp{}
	if _, err := os.Stat(l.dir); errors.Is(err, fs.ErrNotExist) {
		l.gone = true
		return
	}
	root, err := os.OpenRoot(l.dir)
	if err != nil {
		return // every folder is reported gone, as each would fail alone
	}
	defer root.Close()
	for folder, before := range l.before {
		if l.recheck {
			before = nil
		}
		if now, ok := snapshotIn(root, l.dir, folder, before); ok {
			l.now[folder] = now
		}
	}
	if _, ok := l.before[""]; !ok && l.back {
		if now, ok := snapshotIn(root, l.dir, "", nil); ok {
			l.now[""] = now
		}
	}
}

// apply keeps what a look found, if the checkout is still watched, and says
// what changed. A folder Seen added meanwhile is kept as it is.
func (w *Watcher) apply(l *look) (proto.FilesChanged, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := l.t
	if w.trees[l.key] != t {
		return proto.FilesChanged{}, false
	}
	// A checkout whose folder stays gone, such as a removed worktree, is
	// no longer watched; files.watch starts it again. One that comes back
	// is watched from its top folder again, which says it changed.
	if l.gone {
		if t.missing++; t.missing >= goneAfter {
			w.drop(l.key)
		}
	}
	var changed []string
	for folder, before := range l.before {
		now, ok := l.now[folder]
		if l.gone || !ok {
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
	if !l.gone && t.missing > 0 {
		t.missing = 0
		if now, ok := l.now[""]; ok {
			if _, had := t.folders[""]; !had {
				t.folders[""] = now
				changed = append(changed, "")
			}
		}
	}
	if len(changed) == 0 {
		return proto.FilesChanged{}, false
	}
	slices.Sort(changed)
	return proto.FilesChanged{CheckoutParams: t.params, Paths: changed[:min(len(changed), maxChanged)]}, true
}

// Run polls until ctx ends, as often as pace says.
func (w *Watcher) Run(ctx context.Context) {
	var p pace
	wait := pollEvery
	for {
		if !w.anyHeld() {
			select {
			case <-ctx.Done():
				return
			case <-w.held:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-w.after(wait):
		}
		start := w.now()
		w.Poll()
		wait = p.next(w.now().Sub(start))
	}
}

// anyHeld says whether a client holds a checkout.
func (w *Watcher) anyHeld() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, t := range w.trees {
		if len(t.holders) > 0 {
			return true
		}
	}
	return false
}

// maxPollWait is the longest a poll waits for the one before it to be slow.
const maxPollWait = 10 * time.Second

// pace is how long the watcher waits between polls. A slow disk is polled
// less often, so that looking takes about a tenth of the time: the wait is ten
// times the polls' smoothed time, from pollEvery up to maxPollWait. One poll
// slowed by a busy moment moves the smoothed time a quarter of the way, so
// changes are not left unreported for long after it: a single poll of 4.8 s
// once silenced the watcher for 48 s. Under overload, polls that each take
// longer than maxPollWait/2, the wait is twice the last poll, so that looking
// never takes more than a third of the time.
type pace struct{ smoothed time.Duration } // from 0: a first slow poll is one among fast

// next is the wait after a poll that took took.
func (p *pace) next(took time.Duration) time.Duration {
	p.smoothed += (took - p.smoothed) / 4
	return max(pollEvery, min(10*p.smoothed, maxPollWait), 2*took)
}
