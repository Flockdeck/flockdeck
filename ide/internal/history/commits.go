package history

import (
	"maps"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
)

// maxCommits bounds how many commits' sessions are kept; the oldest go first.
const maxCommits = 10000

// CommitAuthor is the session that made a commit, and when that was seen.
type CommitAuthor struct {
	Session string    `json:"session"`
	At      time.Time `json:"at"`
}

// CommitStore keeps which session made which commit, by commit id.
type CommitStore interface {
	Load() (map[string]CommitAuthor, error)
	Save(map[string]CommitAuthor) error
}

// CommitsFile is a CommitStore in one JSON file.
type CommitsFile string

// Load reads the file. A damaged one is moved aside and read as empty: it only
// says which session made a commit, so the history goes on without it.
func (f CommitsFile) Load() (map[string]CommitAuthor, error) {
	m := map[string]CommitAuthor{}
	if _, _, err := statefile.Recover(string(f), &m); err != nil {
		return nil, err
	}
	return m, nil
}

func (f CommitsFile) Save(m map[string]CommitAuthor) error { return statefile.Save(string(f), m) }

// RefMove is HEAD moving to a commit, from the checkout's reflog: when it
// moved, and when the commit was made. git keeps both in whole seconds.
type RefMove struct {
	Commit           string
	Moved, Committed time.Time
}

// commitWriter is the session that made the commit HEAD moved to: the one
// whose shell command was running in the checkout both when the commit was
// made and when HEAD moved to it, by shellWriter's rule. A commit made before
// the command started, as one a checkout or a fast-forward moves to, is no
// one's.
func commitWriter(runs []shellRun, m RefMove) proto.HistoryAuthor {
	// git's times are whole seconds: a command that started within the second
	// covers it.
	whole := slices.Clone(runs)
	for i := range whole {
		whole[i].start = whole[i].start.Truncate(time.Second)
	}
	// The same session, not only the same name: two sessions may share one.
	moved, ok := shellRunAt(whole, m.Moved)
	made, madeOK := shellRunAt(whole, m.Committed)
	if !ok || !madeOK || moved.by.Kind != proto.AuthorSession || made.session != moved.session {
		return proto.HistoryAuthor{}
	}
	return moved.by
}

// MadeBy records that session made the commits ids.
func (b *Book) MadeBy(ids []string, session string) {
	if session == "" || len(ids) == 0 {
		return
	}
	b.lock()
	defer b.mu.Unlock()
	now := b.o.Now()
	for _, id := range ids {
		b.made[id] = CommitAuthor{Session: session, At: now}
	}
	if over := len(b.made) - maxCommits; over > 0 {
		oldest := slices.SortedFunc(maps.Keys(b.made), func(x, y string) int { return b.made[x].At.Compare(b.made[y].At) })
		for _, id := range oldest[:over] {
			delete(b.made, id)
		}
	}
	b.saveCommitsLocked()
}

// CommitSession is the session that made a commit, or "" when that is not
// known.
func (b *Book) CommitSession(id string) string {
	b.lock()
	defer b.mu.Unlock()
	return b.made[id].Session
}

// pruneCommitsLocked drops the commits seen longer ago than history keeps
// versions. The caller holds b.mu.
func (b *Book) pruneCommitsLocked(age time.Duration) {
	cut := b.o.Now().Add(-age)
	n := len(b.made)
	maps.DeleteFunc(b.made, func(_ string, a CommitAuthor) bool { return a.At.Before(cut) })
	if len(b.made) != n {
		b.saveCommitsLocked()
	}
}

func (b *Book) saveCommitsLocked() {
	if b.o.Commits != nil && b.off == nil {
		b.failed("saving which session made each commit", b.o.Commits.Save(b.made))
	}
}

// sweepCommits credits the commits HEAD moved to in dir, since the last look,
// to the session whose shell command made them. It asks git only while a
// session's command is remembered there.
func (b *Book) sweepCommits(dir string) {
	b.lock()
	runs := slices.Clone(b.shells[dir])
	since, seen := b.reflogSeen[dir]
	b.mu.Unlock()
	if len(runs) == 0 {
		return
	}
	if !seen {
		since = slices.MinFunc(runs, func(x, y shellRun) int { return x.start.Compare(y.start) }).start.Truncate(time.Second)
	}
	moves, err := b.o.Source.Moves(dir, since)
	if err != nil {
		return
	}
	latest := since
	byName := map[string][]string{}
	for _, m := range moves {
		if w := commitWriter(runs, m); w.Kind == proto.AuthorSession {
			byName[w.Name] = append(byName[w.Name], m.Commit)
		}
		if m.Moved.After(latest) {
			latest = m.Moved
		}
	}
	b.lock()
	b.reflogSeen[dir] = latest
	b.mu.Unlock()
	for name, ids := range byName {
		b.MadeBy(ids, name)
	}
}
