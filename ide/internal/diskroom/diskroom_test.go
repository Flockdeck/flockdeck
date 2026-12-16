package diskroom

import (
	"bytes"
	"errors"
	"io/fs"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

type rig struct {
	w    *Watch
	logs *bytes.Buffer
	told []proto.HostNotice
	at   time.Time
}

func newRig() *rig {
	r := &rig{logs: &bytes.Buffer{}, at: time.Unix(1_800_000_000, 0)}
	r.w = New("/state", log.New(r.logs, "", 0))
	r.w.now = func() time.Time { return r.at }
	r.w.Tell(func(n proto.HostNotice) { r.told = append(r.told, n) })
	return r
}

func (r *rig) lines() int { return strings.Count(r.logs.String(), "\n") }

func full(path string) error { return &fs.PathError{Op: "write", Path: path, Err: api.ErrDiskFull} }

// A run of refused writes is logged once and told once, then told again now
// and then for windows that connect meanwhile, and ends with the first write
// that works.
func TestARunOfRefusedWritesIsSaidOnceAndEndsWhenOneWorks(t *testing.T) {
	r := newRig()
	if !r.w.Refused("the session list", full("/state/sessions.json")) {
		t.Fatal("a full disk was not taken as one")
	}
	for range 50 {
		r.at = r.at.Add(100 * time.Millisecond)
		r.w.Refused("the audit log", full("/state/audit.log"))
	}
	if r.lines() != 1 || len(r.told) != 1 {
		t.Fatalf("logged %d lines and told %d times for one run:\n%s", r.lines(), len(r.told), r.logs)
	}
	if n := r.told[0]; n.Kind != proto.NoticeDiskFull || !strings.Contains(n.Message, "/state is full") || !strings.Contains(n.Message, "the session list") {
		t.Errorf("told %+v, want where and what", n)
	}
	r.at = r.at.Add(tellEvery)
	r.w.Refused("the audit log", full("/state/audit.log"))
	if len(r.told) != 2 || r.lines() != 1 {
		t.Errorf("after %v: told %d times, logged %d lines", tellEvery, len(r.told), r.lines())
	}

	r.w.Wrote()
	r.w.Wrote()
	if len(r.told) != 3 || r.told[2] != (proto.HostNotice{Kind: proto.NoticeDiskFull}) || r.lines() != 2 {
		t.Errorf("room again: told %+v, logged:\n%s", r.told, r.logs)
	}
	// A later run is a run of its own.
	r.w.Refused("the session list", &fs.PathError{Op: "open", Path: "/state/sessions.json", Err: api.ErrReadOnly})
	if last := r.told[len(r.told)-1]; !strings.Contains(last.Message, "read-only") || r.lines() != 3 {
		t.Errorf("a second run: told %+v, logged:\n%s", last, r.logs)
	}
}

// Another failure is not the disk's, and is left to the caller to log; a
// window that starts listening during a run hears it at once.
func TestOtherFailuresAreTheCallersAndALateListenerHears(t *testing.T) {
	r := newRig()
	if r.w.Refused("the session list", errors.New("permission denied")) || r.lines() != 0 {
		t.Error("another failure was taken as the disk's")
	}
	var nilWatch *Watch
	if nilWatch.Refused("x", full("x")) {
		t.Error("a nil watch took the failure from its caller")
	}
	nilWatch.Wrote()

	w := New("/state", log.New(&bytes.Buffer{}, "", 0))
	w.Refused("the session list", full("/state/sessions.json"))
	var heard []proto.HostNotice
	w.Tell(func(n proto.HostNotice) { heard = append(heard, n) })
	if len(heard) != 1 || heard[0].Message == "" {
		t.Errorf("a late listener heard %+v", heard)
	}
}
