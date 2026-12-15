package gitx

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/heldfile"
)

// statusRecord is one entry of `git status --porcelain -z`: its two-letter
// code, its name, and for a rename or a copy the name it came from.
type statusRecord struct{ code, path, from string }

// statusRecords reads the records of `git status --porcelain -z`.
func statusRecords(out string) []statusRecord {
	var recs []statusRecord
	records := strings.Split(out, "\x00")
	for i := 0; i < len(records); i++ {
		entry := records[i]
		if len(entry) < 4 {
			continue
		}
		rec := statusRecord{code: entry[:2], path: entry[3:]}
		// Either column: a file moved and its new name added with intent to
		// add (`git add -N`) is paired in the working tree's, " R", and its
		// old name was otherwise read as an entry of its own.
		if strings.ContainsAny(rec.code, "RC") {
			i++ // the name it came from follows as its own record
			if i < len(records) {
				rec.from = records[i]
			}
		}
		recs = append(recs, rec)
	}
	return recs
}

// lockWait is how long a command that writes the index waits for another git
// process to let go of it. It is a variable so a test can shorten it.
var lockWait = 3 * time.Second

// writingIndex runs a command that writes the index, waiting out another git
// process that holds it.
//
// Agents commit in their own panes all the time, and the panel's Commit
// pressed at that moment failed on git's index.lock with an explanation whose
// last line, the one saying what to do, was cut from the toast. Their git
// commands are brief, so the command is tried again, every lockPoll, for as
// long as lockWait; a lock that stays is one to say so about, in the reader's
// terms.
//
// The command is tried, not the lock looked at. It used to wait until the lock
// file was gone and then try once more, and a lock gone is not a lock the
// command gets: another brief git, an agent's next command, can have it again
// by then, and on Windows a file just deleted can still be refused to git for
// a moment. The commit then failed on a lock it had already waited for.
func writingIndex(dir, input string, env []string, args ...string) error {
	deadline := time.Now().Add(lockWait)
	heldUntil := time.Now().Add(heldfile.Budget)
	for attempt := 1; ; attempt++ {
		// stdin carries what is too long for a command line: Windows allows
		// one of about 32,000 characters.
		var out bytes.Buffer
		_, err := runToEnv(context.Background(), networkTimeout, dir, env, strings.NewReader(input), &out, args...)
		if err == nil {
			return nil
		}
		lock := indexLockOf(dir, err)
		if lock == "" {
			if !indexOpenElsewhere(err, args) || !time.Now().Before(heldUntil) {
				return err
			}
			time.Sleep(lockPoll)
			continue
		}
		if afterLockedAttempt != nil {
			afterLockedAttempt(attempt)
		}
		if !time.Now().Before(deadline) {
			if _, serr := os.Lstat(lock); serr == nil {
				return indexHeld(lock)
			}
			return err
		}
		time.Sleep(lockPoll)
	}
}

// indexOpenElsewhere reports whether a command that wrote the index failed
// only to put its new index in place: on Windows another program (a virus
// scanner, the search indexer) had the index open, and git's own tries ran
// out. It is so only for commands that do the same again when run again,
// and none that moves a ref before the index is written, as a commit does.
func indexOpenElsewhere(failure error, args []string) bool {
	rest := afterConfig(args)
	return runtime.GOOS == "windows" && len(rest) > 0 && rerunnable[rest[0]] &&
		strings.Contains(ErrorOutput(failure), "unable to write new index file")
}

// rerunnable are the commands that only change the index and the working
// tree as their arguments say, so that a second run gives what the first
// would have.
var rerunnable = map[string]bool{"add": true, "rm": true, "restore": true, "update-index": true}

// lockPoll is how long writingIndex waits between tries while another git
// holds the index.
const lockPoll = 100 * time.Millisecond

// afterLockedAttempt, when set, is called by writingIndex after each try that
// met a lock, with the number of the try, and by waitForIndex once a command
// met it, so that a test can let go of the lock at a chosen try and not at a
// chosen time.
var afterLockedAttempt func(attempt int)

// indexLockOf is asked after a command that writes the index has failed with
// failure. When another git process held the index, the failure names the lock
// and this is the lock's path. It is empty when the failure was something
// else.
func indexLockOf(dir string, failure error) string {
	// A lock that is there is not what made the command fail unless the
	// failure names it: a hook's rejection or a missing identity with another
	// git's lock in place was reported as the lock.
	if !strings.Contains(failure.Error(), "index.lock") {
		return ""
	}
	out, err := run(dir, "rev-parse", "--git-path", "index.lock")
	if err != nil {
		return ""
	}
	lock := strings.TrimSpace(out)
	if !filepath.IsAbs(lock) {
		lock = filepath.Join(dir, lock)
	}
	return lock
}

// waitForIndex is asked after a command that writes the index has failed with
// failure. lock is empty when no other git process held the index, so the
// failure was something else; otherwise it is the lock's path, and held says
// whether it was still there after lockWait.
//
// The lock is usually gone by the time anyone looks, because the other git was
// brief (which is the point of waiting for it). So a failure that names the
// lock file counts as having met it even when the file is no longer there.
func waitForIndex(dir string, failure error) (lock string, held bool) {
	// As indexLockOf: only a failure that names the lock is one it caused.
	if !strings.Contains(failure.Error(), "index.lock") {
		return "", false
	}
	out, err := run(dir, "rev-parse", "--git-path", "index.lock")
	if err != nil {
		return "", false
	}
	lock = strings.TrimSpace(out)
	if !filepath.IsAbs(lock) {
		lock = filepath.Join(dir, lock)
	}
	if afterLockedAttempt != nil {
		afterLockedAttempt(1)
	}
	there := func() bool { _, serr := os.Lstat(lock); return serr == nil }
	for deadline := time.Now().Add(lockWait); there() && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	return lock, there()
}

// indexHeld is what a command that could not get at the index says.
func indexHeld(lock string) error {
	return &gitError{"another git command is using this repository right now; try again in a moment. " +
		"If nothing is running, " + lock + " was left behind by one that stopped part way, and deleting it lets git go on."}
}
