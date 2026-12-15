package expiry

import (
	"path/filepath"
	"testing"
	"time"
)

// check is one check at now of the things keys, all past their age, against
// the findings kept at path: what it may delete.
func check(t *testing.T, path string, now time.Time, keys ...string) []string {
	t.Helper()
	c := At(Load(path), now)
	var due []string
	for _, k := range keys {
		if c.Due(k) {
			due = append(due, k)
		}
	}
	if err := Save(path, c.Found(due...)); err != nil {
		t.Fatal(err)
	}
	return due
}

// A thing past its age goes only once a check Confirm before found it so
// too: a clock jumped forward a month and back within that deletes nothing.
func TestAClockJumpedForwardAndBackDeletesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seen")
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	jumped := at.AddDate(0, 1, 0)
	if due := check(t, path, jumped, "a", "b"); len(due) != 0 {
		t.Fatalf("deleted at the first sighting: %v", due)
	}
	if due := check(t, path, jumped.Add(time.Hour), "a", "b"); len(due) != 0 {
		t.Fatalf("deleted an hour later: %v", due)
	}
	// The clock is put right, and nothing is past its age any more.
	if due := check(t, path, at.Add(2*time.Hour)); len(due) != 0 {
		t.Fatalf("deleted with the clock put right: %v", due)
	}
	// Past its age again, it waits from now.
	if due := check(t, path, at.Add(Confirm), "a"); len(due) != 0 {
		t.Fatalf("a sighting from before the clock was put right counted: %v", due)
	}
}

// Seen past its age by two checks Confirm apart, it goes, and is forgotten;
// a sighting from a time still to come, after the clock went back, counts
// from now.
func TestAThingSeenPastItsAgeTwiceGoes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seen")
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	check(t, path, at, "a")
	if due := check(t, path, at.Add(Confirm-time.Minute), "a"); len(due) != 0 {
		t.Fatalf("deleted before Confirm: %v", due)
	}
	if due := check(t, path, at.Add(Confirm), "a"); len(due) != 1 {
		t.Fatalf("not deleted after Confirm: %v", due)
	}
	if due := check(t, path, at.Add(Confirm+time.Minute), "a"); len(due) != 0 {
		t.Fatalf("a thing deleted was remembered: %v", due)
	}
	check(t, path, at.Add(48*time.Hour), "b")
	if due := check(t, path, at.Add(Confirm+2*time.Hour), "b"); len(due) != 0 {
		t.Fatalf("a sighting from the future counted: %v", due)
	}
}
