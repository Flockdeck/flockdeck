// Package history keeps earlier versions of the text files in open projects,
// so that a change can be compared with what was there before and undone.
//
// The Book is the core: what is kept, for how long, and who wrote it. It reads
// files through a Source and keeps versions in a Store, both ports that the
// host fills with the checkout on disk and a folder in its state directory.
package history

import (
	"bytes"
	"errors"
	"log"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/diskroom"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/expiry"
	"github.com/jmwri/flockdeck/internal/guard"
)

const (
	// MaxSize is the largest file kept. Larger ones are not text a person
	// edits by hand often enough to want its history.
	MaxSize = 1 << 20
	// sniff is how much of a file is looked at for a NUL, which marks it as
	// not text.
	sniff = 8000
	// claimFor is how long after a version was seen with no known writer a
	// writer that reports the same content may still claim it: a session's
	// edit can reach the watcher before the session says it made it.
	claimFor = 10 * time.Second
	// gitFor is how long after a git command ends what changes on disk is
	// taken to be git's.
	gitFor = 3 * time.Second
	// pruneEvery is how many new versions are kept between prunes.
	pruneEvery = 50
)

// Entry is one kept version. Dir is the checkout's folder and Path the file
// in it, with forward slashes.
type Entry struct {
	ID       string              `json:"id"`
	Dir      string              `json:"dir"`
	Path     string              `json:"path"`
	At       time.Time           `json:"at"`
	By       proto.HistoryAuthor `json:"by"`
	Hash     string              `json:"hash"`
	Size     int64               `json:"size"`
	Restored bool                `json:"restored,omitempty"`
}

// Source reads the files of a checkout.
type Source interface {
	// Read returns a file's contents, refusing what may not be read: git's
	// own files, links out of the checkout, the host's state.
	Read(dir, rel string) ([]byte, error)
	// Exists says whether the file is there now.
	Exists(dir, rel string) bool
	// Ignored returns which of rels git ignores.
	Ignored(dir string, rels []string) map[string]bool
	// Write replaces a file if it is still at version expected ("" for one
	// that must not exist).
	Write(dir, rel, expected string, data []byte) error
	// Version identifies contents, as Write's expected does.
	Version(data []byte) string
	// Repos lists the repositories of the project folder dir, by their paths
	// in it, when it holds repositories rather than being in one; nil when
	// it is in one.
	Repos(dir string) []string
	// Modified lists the tracked files of repository repo of dir ("" for all
	// of dir) that differ from the commit checked out and are there now, named
	// by their paths in dir, each with a stamp that changes when the file does.
	Modified(dir, repo string) (map[string]string, error)
	// Committed returns the checked-out commit's version of each of rels that
	// has one of at most MaxSize bytes. An error says git did not give them
	// all; those it did are returned with it.
	Committed(dir string, rels []string) (map[string][]byte, error)
	// ModTime is when a file was last written, and false when that cannot be
	// read.
	ModTime(dir, rel string) (time.Time, bool)
	// Moves reads where HEAD moved in dir from since on, newest first.
	Moves(dir string, since time.Time) ([]RefMove, error)
}

// Store keeps versions.
type Store interface {
	// Entries returns every version kept, oldest first.
	Entries() ([]Entry, error)
	// Add keeps e, and data under e.Hash unless it is there already.
	Add(e Entry, data []byte) error
	// Update records a change to an entry already added.
	Update(e Entry) error
	// Blob returns the contents kept under hash.
	Blob(hash string) ([]byte, error)
	// Keep rewrites the store to hold only keep, and drops the contents no
	// entry of it names.
	Keep(keep []Entry) error
}

// Limits bound what is kept.
type Limits struct {
	Age   time.Duration
	Bytes int64
}

// Options are what a Book needs.
type Options struct {
	Store  Store
	Source Source
	Now    func() time.Time
	// Limits is asked at each prune, so a change in settings applies.
	Limits func() Limits
	// Commits keeps which session made which commit. It may be nil.
	Commits CommitStore
	// Log is told what history could not keep. Nil discards.
	Log *log.Logger
	// Seen is the file that keeps which versions a prune found past the age
	// limit, for the next prune (see package expiry). Empty keeps them for
	// as long as the Book is open.
	Seen string
	// Disk is told of versions the disk refused, which are then not logged
	// each, and of the next one kept. It may be nil.
	Disk *diskroom.Watch
}

// Book is the local history of every checkout.
type Book struct {
	o Options

	// loaded is closed once the store has been read. Everything that holds
	// mu waits for it first.
	loaded chan struct{}
	// off is why the store could not be read: history then keeps nothing
	// until the host starts again, so that what it holds is not written over.
	off error

	mu      sync.Mutex
	entries []Entry // oldest first
	next    int
	added   int                            // since the last prune
	gitTill map[string]time.Time           // checkout folder to when git's changes end
	gitNow  map[string]int                 // git commands running in a checkout
	swept   map[sweepKey]map[string]string // what a plan sweeps to Modified's last answer
	shells  map[string][]shellRun          // checkout folder to sessions' shell commands
	// made is which session made which commit; reflogSeen is how far each
	// checkout's reflog has been read.
	made map[string]CommitAuthor
	// seen is which versions a prune found past the age limit, and since when.
	seen       expiry.Found
	reflogSeen map[string]time.Time
	plans      map[sweepKey]*sweepPlan // what each sweeps to its next sweep
	repos      map[string][]string     // checkout folder to its repositories, when a folder of them
}

// ErrNotFound is the answer for a version that is not kept.
var ErrNotFound = errors.New("that version is no longer kept")

// ErrChanged is the answer when the file no longer holds the version it
// was expected to.
var ErrChanged = errors.New("the file changed since that version")

// ErrNotKept is the answer when the file as it is now cannot be kept first.
var ErrNotKept = errors.New("the file as it is now is too large or not text, so it cannot be kept before it is replaced")

// failed logs err, from doing what, when there is one: history goes on
// without what it could not keep. A full disk is said once for all of them.
func (b *Book) failed(what string, err error) {
	if err != nil && !b.o.Disk.Refused("local history", err) && b.o.Log != nil {
		b.o.Log.Printf("history: %s: %v", what, err)
	}
}

// Open returns the book at once and reads what the store holds, and prunes
// it, in the background: a long history took the host a fifth of a second to
// read before it could answer anyone. Whatever needs the history waits for it.
func Open(o Options) *Book {
	b := &Book{o: o, loaded: make(chan struct{}), gitTill: map[string]time.Time{}, gitNow: map[string]int{}, swept: map[sweepKey]map[string]string{}, shells: map[string][]shellRun{},
		made: map[string]CommitAuthor{}, seen: expiry.Found{}, reflogSeen: map[string]time.Time{}, plans: map[sweepKey]*sweepPlan{}, repos: map[string][]string{}}
	go func() {
		defer guard.Recover("reading local history")
		defer close(b.loaded)
		if err := b.load(); err != nil {
			b.off = err
			b.entries = nil
			b.failed("it could not be read, so no version is kept until Flockdeck starts again", err)
		}
	}()
	return b
}

// load reads the store and prunes it, before anything else holds mu.
func (b *Book) load() error {
	all, err := b.o.Store.Entries()
	if err != nil {
		return err
	}
	b.entries = all
	if b.o.Seen != "" {
		b.seen = expiry.Load(b.o.Seen)
	}
	if b.o.Commits != nil {
		made, err := b.o.Commits.Load()
		if err != nil {
			return err
		}
		b.made = made
	}
	for _, e := range all {
		if n, err := strconv.Atoi(e.ID); err == nil && n >= b.next {
			b.next = n + 1
		}
	}
	return b.prune()
}

// lock holds mu once the store has been read.
func (b *Book) lock() {
	<-b.loaded
	b.mu.Lock()
}

// errOff is what keeping a version says while history is off.
var errOff = errors.New("local history could not be read when Flockdeck started")

// Text reports whether data is kept: small enough, and with no NUL.
func Text(data []byte) bool {
	return len(data) <= MaxSize && bytes.IndexByte(data[:min(len(data), sniff)], 0) < 0
}

// keptPath says whether rel is a path history keeps at all: not git's own.
func keptPath(rel string) bool {
	for part := range strings.SplitSeq(rel, "/") {
		if strings.EqualFold(strings.TrimRight(part, ". "), ".git") {
			return false
		}
	}
	return rel != "" && rel != "."
}

// Record keeps the file as it is now, written by by. Nothing is kept for a
// file that is ignored, not text, too large or gone, or that is the same as
// its newest version. A known writer of the same content just seen with no
// writer claims that version.
func (b *Book) Record(dir, rel string, by proto.HistoryAuthor) {
	b.RecordAll(dir, []string{rel}, by)
}

// RecordAll is Record for several files of one checkout, asking git once
// which are ignored.
func (b *Book) RecordAll(dir string, rels []string, by proto.HistoryAuthor) {
	rels = kept(rels)
	if len(rels) == 0 {
		return
	}
	b.record(dir, rels, by, b.o.Source.Ignored(dir, rels))
}

// kept is rels without the paths history never keeps.
func kept(rels []string) []string {
	return slices.DeleteFunc(slices.Clone(rels), func(r string) bool { return !keptPath(r) })
}

// record keeps rels as they are now, skipping the ignored ones.
func (b *Book) record(dir string, rels []string, by proto.HistoryAuthor, ignored map[string]bool) {
	for _, rel := range rels {
		if ignored[rel] {
			continue
		}
		data, err := b.o.Source.Read(dir, rel)
		if err != nil || !Text(data) {
			continue
		}
		_, err = b.add(dir, rel, by, data, false)
		b.failed("recording a version", err)
	}
}

// Keeping returns keep, which records data as a version of rel, one of rels,
// and gives its id, or "" for a file history does not keep. A writer that has
// the bytes it read and wrote names those versions exactly, which reading the
// file again after the write would not if something else wrote it meanwhile.
// Git is asked once which of rels it ignores.
func (b *Book) Keeping(dir string, rels []string) func(rel string, data []byte, by proto.HistoryAuthor) string {
	rels = kept(rels)
	ignored := map[string]bool{}
	if len(rels) > 0 {
		ignored = b.o.Source.Ignored(dir, rels)
	}
	return func(rel string, data []byte, by proto.HistoryAuthor) string {
		if !slices.Contains(rels, rel) || ignored[rel] || !Text(data) {
			return ""
		}
		id, err := b.add(dir, rel, by, data, false)
		b.failed("recording a version", err)
		return id
	}
}

// Changed is Record for files seen to change with no known writer. The writer
// is git if a git command was running in the checkout or had just ended, and
// otherwise the session whose shell command was running there when the file
// was written, if there was one and only one. A file with no versions kept first gets the commit's version, as
// git's, so that its first change can be undone: the file was not kept before
// it changed.
func (b *Book) Changed(dir string, rels []string) {
	rels = kept(rels)
	if len(rels) == 0 {
		return
	}
	by := proto.HistoryAuthor{}
	var fresh []string
	b.lock()
	b.nudgeLocked(dir, rels)
	git := b.gitBusyLocked(dir)
	shells := slices.Clone(b.shells[dir])
	if git {
		// What was committed may be changing too.
		by.Kind = proto.AuthorGit
	} else {
		for _, rel := range rels {
			if _, i := b.latest(dir, rel); i < 0 {
				fresh = append(fresh, rel)
			}
		}
	}
	b.mu.Unlock()
	ignored := b.o.Source.Ignored(dir, rels)
	fresh = slices.DeleteFunc(fresh, func(r string) bool { return ignored[r] })
	if len(fresh) > 0 {
		// A file's first version in the book is its committed one. One git
		// did not give is said, not taken for a file with none.
		base, err := b.o.Source.Committed(dir, fresh)
		b.failed("reading the committed versions of what changed", err)
		for _, rel := range fresh {
			if data, ok := base[rel]; ok && Text(data) {
				_, err := b.add(dir, rel, proto.HistoryAuthor{Kind: proto.AuthorGit}, data, false)
				b.failed("recording a committed version", err)
			}
		}
	}
	if git || len(shells) == 0 {
		b.record(dir, rels, by, ignored)
		return
	}
	for _, rel := range rels {
		writer := proto.HistoryAuthor{}
		if at, ok := b.o.Source.ModTime(dir, rel); ok {
			writer = shellWriter(shells, at)
		}
		b.record(dir, []string{rel}, writer, ignored)
	}
}

// GitBusy says whether a git command of the host's is running in dir, as
// Git marks them, or has just ended.
func (b *Book) GitBusy(dir string) bool {
	b.lock()
	defer b.mu.Unlock()
	return b.gitBusyLocked(dir)
}

// gitBusyLocked says whether a git command is running in dir or has just
// ended. The caller holds b.mu.
func (b *Book) gitBusyLocked(dir string) bool {
	return b.gitNow[dir] > 0 || b.o.Now().Before(b.gitTill[dir])
}

// Git marks a git command running in dir and keeps rels, the files it names,
// as they are before it. The returned func marks it ended and keeps, as
// git's, what it changed of the files with versions kept: the watcher sees
// only the folders a client has open.
func (b *Book) Git(dir string, rels []string) (done func()) {
	b.RecordAll(dir, rels, proto.HistoryAuthor{})
	b.lock()
	b.gitNow[dir]++
	b.mu.Unlock()
	return func() {
		b.lock()
		if b.gitNow[dir]--; b.gitNow[dir] <= 0 {
			delete(b.gitNow, dir)
		}
		b.gitTill[dir] = b.o.Now().Add(gitFor)
		known := b.paths(dir)
		b.mu.Unlock()
		b.RecordAll(dir, known, proto.HistoryAuthor{Kind: proto.AuthorGit})
	}
}

// paths is every file of dir with versions kept.
func (b *Book) paths(dir string) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range b.entries {
		if e.Dir == dir && !seen[e.Path] {
			seen[e.Path] = true
			out = append(out, e.Path)
		}
	}
	return out
}

// add keeps a version of a file and gives its id, or says why it could not.
// A version the same as the newest is kept already, under that one's id.
func (b *Book) add(dir, rel string, by proto.HistoryAuthor, data []byte, restored bool) (string, error) {
	hash := b.o.Source.Version(data)
	now := b.o.Now()
	b.lock()
	defer b.mu.Unlock()
	if last, i := b.latest(dir, rel); i >= 0 && last.Hash == hash && !restored {
		// A writer claims a version seen a moment ago with none. One seen at a
		// time still to come was seen before the clock went back, at a time
		// nobody can tell, and is left as it is.
		if since := now.Sub(last.At); last.By.Kind == proto.AuthorUnknown && by.Kind != proto.AuthorUnknown && since >= 0 && since < claimFor {
			last.By = by
			if b.o.Store.Update(last) == nil {
				b.entries[i] = last
			}
		}
		return last.ID, nil
	}
	if b.off != nil {
		return "", errOff
	}
	e := Entry{ID: strconv.Itoa(b.next), Dir: dir, Path: rel, At: now, By: by, Hash: hash, Size: int64(len(data)), Restored: restored}
	if err := b.o.Store.Add(e, data); err != nil {
		return "", err
	}
	b.o.Disk.Wrote()
	b.next++
	b.entries = append(b.entries, e)
	if b.added++; b.added >= pruneEvery {
		b.failed("pruning", b.prune())
	}
	return e.ID, nil
}

// latest is the newest version of a file, and its index, or -1.
func (b *Book) latest(dir, rel string) (Entry, int) {
	for i := len(b.entries) - 1; i >= 0; i-- {
		if e := b.entries[i]; e.Dir == dir && e.Path == rel {
			return e, i
		}
	}
	return Entry{}, -1
}

// File returns a file's versions, newest first.
func (b *Book) File(dir, rel string) []Entry {
	b.lock()
	defer b.mu.Unlock()
	var out []Entry
	for i := len(b.entries) - 1; i >= 0; i-- {
		if e := b.entries[i]; e.Dir == dir && e.Path == rel {
			out = append(out, e)
		}
	}
	return out
}

// FolderFile is a file under a folder with its newest version.
type FolderFile struct {
	Latest Entry
	Count  int
	Exists bool
}

// Folder returns the files under folder ("" for the whole checkout) that
// have versions kept, deleted ones included, newest change first.
func (b *Book) Folder(dir, folder string) []FolderFile {
	folder = strings.Trim(path.Clean("/"+folder), "/")
	b.lock()
	byPath := map[string]*FolderFile{}
	var order []string
	for i := len(b.entries) - 1; i >= 0; i-- {
		e := b.entries[i]
		if e.Dir != dir || (folder != "" && !strings.HasPrefix(e.Path, folder+"/")) {
			continue
		}
		f := byPath[e.Path]
		if f == nil {
			f = &FolderFile{Latest: e}
			byPath[e.Path] = f
			order = append(order, e.Path)
		}
		f.Count++
	}
	b.mu.Unlock()
	out := make([]FolderFile, 0, len(order))
	for _, p := range order {
		f := byPath[p]
		f.Exists = b.o.Source.Exists(dir, p)
		out = append(out, *f)
	}
	return out
}

// Content returns a version of a file and what it held.
func (b *Book) Content(dir, rel, id string) (Entry, []byte, error) {
	e, err := b.find(dir, rel, id)
	if err != nil {
		return Entry{}, nil, err
	}
	data, err := b.o.Store.Blob(e.Hash)
	return e, data, err
}

func (b *Book) find(dir, rel, id string) (Entry, error) {
	b.lock()
	defer b.mu.Unlock()
	for _, e := range b.entries {
		if e.ID == id && e.Dir == dir && e.Path == rel {
			return e, nil
		}
	}
	return Entry{}, ErrNotFound
}

// Restore puts a version back. The file as it is now is kept first, so the
// restore can itself be undone; a file that cannot be kept is not replaced.
// With while set, the file must still hold that version, or ErrChanged: a
// write that history never saw, such as one from a terminal, is not lost.
func (b *Book) Restore(dir, rel, id, while string) error {
	_, data, err := b.Content(dir, rel, id)
	if err != nil {
		return err
	}
	var want Entry
	if while != "" {
		if want, err = b.find(dir, rel, while); err != nil {
			return err
		}
	}
	expected := ""
	if !b.o.Source.Exists(dir, rel) {
		if while != "" {
			return ErrChanged
		}
	} else {
		now, err := b.o.Source.Read(dir, rel)
		if err != nil {
			return err
		}
		if while != "" && b.o.Source.Version(now) != want.Hash {
			return ErrChanged
		}
		if !Text(now) {
			return ErrNotKept
		}
		if _, err := b.add(dir, rel, proto.HistoryAuthor{}, now, false); err != nil {
			return err
		}
		expected = b.o.Source.Version(now)
	}
	if err := b.o.Source.Write(dir, rel, expected, data); err != nil {
		return err
	}
	// The file is back; a version not recorded is only a gap in the list.
	_, err = b.add(dir, rel, proto.HistoryAuthor{Kind: proto.AuthorYou}, data, true)
	b.failed("recording the restored version", err)
	return nil
}

// Prune drops versions older than the age limit, then the oldest until what
// is kept fits the size limit. Each content counts once, however many
// versions share it.
func (b *Book) Prune() error {
	b.lock()
	defer b.mu.Unlock()
	return b.prune()
}

func (b *Book) prune() error {
	b.added = 0
	l := b.o.Limits()
	b.pruneCommitsLocked(l.Age)
	now := b.o.Now()
	cut := now.Add(-l.Age)
	// A version past the age limit goes only once an earlier prune found it
	// so too, expiry.Confirm before: a clock set forward does not take the
	// history at once.
	old := expiry.At(b.seen, now)
	keep := fitSize(slices.DeleteFunc(slices.Clone(b.entries), func(e Entry) bool { return e.At.Before(cut) && old.Due(e.ID) }), l.Bytes)
	kept := map[string]bool{}
	for _, e := range keep {
		kept[e.ID] = true
	}
	seen := old.Found()
	maps.DeleteFunc(seen, func(id string, _ int64) bool { return !kept[id] })
	if !maps.Equal(seen, b.seen) {
		b.seen = seen
		if b.o.Seen != "" {
			b.failed("keeping which versions are past the age limit", expiry.Save(b.o.Seen, seen))
		}
	}
	if len(keep) == len(b.entries) || b.off != nil {
		return nil
	}
	if err := b.o.Store.Keep(keep); err != nil {
		return err
	}
	b.entries = keep
	return nil
}

// logBytes is about what e takes in the log and in memory, so that versions
// sharing one content still count towards the size limit.
func (e Entry) logBytes() int64 { return 200 + int64(len(e.Dir)+len(e.Path)) }

// Proto is e as clients see it.
func (e Entry) Proto() proto.HistoryEntry {
	return proto.HistoryEntry{ID: e.ID, Path: e.Path, At: e.At.UTC().Format(time.RFC3339), By: e.By, Size: e.Size, Restored: e.Restored}
}

// keptNewest is how many of each file's newest versions size is the last to
// take: the one before a change and the one after, or a deleted file's last.
const keptNewest = 2

// fitSize is entries, oldest first, less the oldest versions that take them
// over limit: the size of each distinct content and every version's line in
// the log. A file's keptNewest newest versions go only once no other version
// is left to drop, so one file saved over and over gives up its own old
// versions before another file's recent ones.
func fitSize(entries []Entry, limit int64) []Entry {
	uses := map[string]int{}
	var total int64
	for _, e := range entries {
		if uses[e.Hash] == 0 {
			total += e.Size
		}
		uses[e.Hash]++
		total += e.logBytes()
	}
	if total <= limit {
		return entries
	}
	type file struct{ dir, path string }
	newer := map[file]int{}
	among := make([]bool, len(entries)) // among its file's keptNewest newest
	for i := len(entries) - 1; i >= 0; i-- {
		k := file{entries[i].Dir, entries[i].Path}
		among[i] = newer[k] < keptNewest
		newer[k]++
	}
	gone := make([]bool, len(entries))
	drop := func(i int) {
		e := entries[i]
		gone[i] = true
		total -= e.logBytes()
		if uses[e.Hash]--; uses[e.Hash] == 0 {
			total -= e.Size
		}
	}
	for _, spare := range []bool{false, true} {
		for i := 0; i < len(entries) && total > limit; i++ {
			if !gone[i] && (spare || !among[i]) {
				drop(i)
			}
		}
	}
	out := entries[:0:0]
	for i, e := range entries {
		if !gone[i] {
			out = append(out, e)
		}
	}
	return out
}
