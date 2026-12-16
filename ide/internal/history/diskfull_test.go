package history

import (
	"bytes"
	"io/fs"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/diskroom"
)

// fullStore is a DiskStore on a disk with no room while full is set.
type fullStore struct {
	*DiskStore
	full bool
}

func (s *fullStore) Add(e Entry, data []byte) error {
	if s.full {
		return &fs.PathError{Op: "write", Path: "history/blobs", Err: api.ErrDiskFull}
	}
	return s.DiskStore.Add(e, data)
}

// Versions the disk had no room for are logged as one full disk, not a line
// each to a log on that same disk; the first kept once there is room ends
// it, with no restart.
func TestVersionsOnAFullDiskAreSaidOnce(t *testing.T) {
	f := newFixture(t)
	store := &fullStore{DiskStore: f.store, full: true}
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	f.Book = Open(Options{Store: store, Source: f.src, Log: logger, Disk: diskroom.New("/state", logger),
		Now: func() time.Time { return f.now }, Limits: func() Limits { return f.lim }})
	<-f.loaded
	for i := range 20 {
		f.save("a.go", strings.Repeat("x", i+1), you)
	}
	store.full = false
	f.save("a.go", "kept", you)
	if n := strings.Count(logs.String(), "\n"); n != 2 || !strings.Contains(logs.String(), "local history") {
		t.Errorf("logged %d lines, want the full disk and room again:\n%s", n, logs.String())
	}
	if got := texts(t, f, "a.go"); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("a.go has %q", got)
	}
}
