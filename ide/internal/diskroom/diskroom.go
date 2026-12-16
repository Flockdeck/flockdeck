// Package diskroom follows the state directory's disk refusing writes, for
// want of room or because it takes none: the host goes on without what it
// could not save, says so once, and says so again when writes work again.
//
// Each refused write logged a line of its own before, sessions.json's every
// 300 ms, to a log on the same full disk, and nobody at a window heard.
package diskroom

import (
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// tellEvery is how often windows are told again while writes are refused, so
// that one that connects meanwhile hears it too.
const tellEvery = 10 * time.Second

// Watch is the state of one directory's disk. Its methods do nothing on a nil
// Watch, which Refused says nothing of.
type Watch struct {
	dir string
	log *log.Logger
	now func() time.Time

	mu       sync.Mutex
	tell     func(proto.HostNotice)
	what     string // what the disk first refused; empty while it takes writes
	readOnly bool
	told     time.Time
}

// New follows the disk holding dir, logging to logger.
func New(dir string, logger *log.Logger) *Watch {
	return &Watch{dir: dir, log: logger, now: time.Now}
}

// Tell sends notices to tell from now on, the one in force at once.
func (w *Watch) Tell(tell func(proto.HostNotice)) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tell = tell
	if w.what != "" {
		w.say()
	}
}

// Refused reports whether err is the disk refusing a write of what, full or
// read-only. The first refusal of a run is logged and told; the rest are not
// logged. Any other error is the caller's to log.
func (w *Watch) Refused(what string, err error) bool {
	readOnly := api.ReadOnly(err)
	if w == nil || !readOnly && !api.DiskFull(err) {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.what == "" {
		w.what, w.readOnly = what, readOnly
		w.log.Printf("diskroom: %s (%v)", w.message(), err)
	} else if w.now().Sub(w.told) < tellEvery {
		return true
	}
	w.say()
	return true
}

// Wrote is told of a write to the directory that worked: a run of refusals
// ends with it.
func (w *Watch) Wrote() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.what == "" {
		return
	}
	w.what = ""
	w.log.Printf("diskroom: the disk holding %s takes writes again", w.dir)
	if w.tell != nil {
		w.tell(proto.HostNotice{Kind: proto.NoticeDiskFull})
	}
}

// say tells the notice in force. The caller holds mu.
func (w *Watch) say() {
	w.told = w.now()
	if w.tell != nil {
		w.tell(proto.HostNotice{Kind: proto.NoticeDiskFull, Message: w.message()})
	}
}

func (w *Watch) message() string {
	if w.readOnly {
		return fmt.Sprintf("The disk holding %s is read-only, so Flockdeck could not save %s. It goes on, and saves again once the disk takes writes.", w.dir, w.what)
	}
	return fmt.Sprintf("The disk holding %s is full, so Flockdeck could not save %s. Free some space: Flockdeck saves again once there is room.", w.dir, w.what)
}
