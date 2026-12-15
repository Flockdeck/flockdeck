package claude

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A session names each file it changed once, and at most maxTouched of them,
// so a session that rewrites a whole tree holds a bounded list.
func TestTheFilesASessionTouchedAreBounded(t *testing.T) {
	dir := t.TempDir()
	s := &session{Session: proto.Session{Checkout: dir}}
	for i := range maxTouched + 100 {
		s.touch(filepath.Join(dir, "src", fmt.Sprintf("f%04d.go", i)), time.Time{})
		s.touch(filepath.Join(dir, "src", "f0000.go"), time.Time{})
	}
	if len(s.FilesTouched) != maxTouched {
		t.Fatalf("%d files kept", len(s.FilesTouched))
	}
	if s.FilesTouched[0] != "src/f0000.go" || s.FilesTouched[1] != "src/f0001.go" {
		t.Errorf("kept %v", s.FilesTouched[:2])
	}
}

// Writes keep each file once, at the time it was last written, newest
// first, and only the latest MaxWrites: a file written again moves to the
// front with its new time, which FilesTouched, written once, cannot say.
func TestASessionsLatestWritesAreKeptWithTheirTimes(t *testing.T) {
	dir := t.TempDir()
	s := &session{Session: proto.Session{Checkout: dir}}
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for i := range proto.MaxWrites + 5 {
		s.touch(filepath.Join(dir, "src", fmt.Sprintf("f%02d.go", i)), at.Add(time.Duration(i)*time.Second))
	}
	again := at.Add(time.Hour)
	s.touch(filepath.Join(dir, "src", "f10.go"), again)
	if len(s.Writes) != proto.MaxWrites {
		t.Fatalf("%d writes kept", len(s.Writes))
	}
	want := []proto.FileWrite{
		{Path: "src/f10.go", At: again.Format(time.RFC3339)},
		{Path: "src/f24.go", At: at.Add(24 * time.Second).Format(time.RFC3339)},
	}
	if s.Writes[0] != want[0] || s.Writes[1] != want[1] {
		t.Errorf("newest writes %v", s.Writes[:2])
	}
	seen := map[string]bool{}
	for _, w := range s.Writes {
		if seen[w.Path] {
			t.Errorf("%s kept twice", w.Path)
		}
		seen[w.Path] = true
	}
}

// A file written again changes no count, only Writes, and the devices still
// hear of it.
func TestARewriteIsAChangeTheDevicesHear(t *testing.T) {
	a := proto.Session{FilesTouched: []string{"a.go"}, Writes: []proto.FileWrite{{Path: "a.go", At: "2026-12-15T10:00:00Z"}}}
	b := a
	b.Writes = []proto.FileWrite{{Path: "a.go", At: "2026-12-15T10:05:00Z"}}
	if same(a, b) {
		t.Error("a rewrite is not told")
	}
}
