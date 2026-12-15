// Package expiry decides when something kept for an age may be deleted, in a
// way a wrong clock cannot hurry. The age is by the wall clock, which must
// hold across restarts, and a clock set a month forward, by mistake or by a
// failed sync, would make everything kept look a month old at once. So a
// thing past its age is deleted only once an earlier check, Confirm before,
// found it past its age too: a clock that jumps forward and back within
// Confirm deletes nothing, and one that goes back starts the wait again. The
// findings of each check are kept for the next, on disk where the age must
// hold across restarts.
package expiry

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"time"

	"github.com/jmwri/flockdeck/internal/store"
)

// Confirm is how long before a check another must have found a thing past
// its age for that check to delete it.
const Confirm = 12 * time.Hour

// maxFile is the largest file of findings read: one larger was not written
// here, and is read as none.
const maxFile = 4 << 20

// Found is what checks found past its age, each since when, in Unix seconds.
type Found map[string]int64

// Load reads the findings kept at path. Findings that cannot be read are
// none, which only puts deletion off.
func Load(path string) Found {
	found := Found{}
	if fi, err := os.Stat(path); err != nil || fi.Size() > maxFile {
		return found
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &found)
	}
	return found
}

// Save keeps found at path for the next check. With none, the file goes.
func Save(path string, found Found) error {
	if len(found) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(found)
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, data)
}

// Check is one check at now, against what earlier checks found.
type Check struct {
	now    time.Time
	before Found
	found  Found
}

// At starts a check at now, against before.
func At(before Found, now time.Time) *Check {
	return &Check{now: now, before: before, found: Found{}}
}

// Due is asked of a thing, named by key, that is past its age by the clock
// now: it says whether a check Confirm or more before found it past its age
// too, and so whether it may go. It is noted either way.
func (c *Check) Due(key string) bool {
	first, ok := c.before[key]
	now := c.now.Unix()
	// Not seen before, or seen at a time still to come: the clock went back
	// since, so that sighting says nothing.
	if !ok || first > now {
		first = now
	}
	c.found[key] = first
	return now-first >= int64(Confirm/time.Second)
}

// Found is what this check found, for the next: only the things Due was
// asked of, so that one no longer past its age is forgotten, and without
// those deleted.
func (c *Check) Found(deleted ...string) Found {
	out := maps.Clone(c.found)
	for _, k := range deleted {
		delete(out, k)
	}
	return out
}
