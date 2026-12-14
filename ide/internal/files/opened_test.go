package files

import (
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// blockedHistory holds every Record until released, and counts how many run
// at once.
type blockedHistory struct {
	mu       sync.Mutex
	now, max int
	release  chan struct{}
}

func (h *blockedHistory) Record(string, string, proto.HistoryAuthor) {
	h.mu.Lock()
	h.now++
	h.max = max(h.max, h.now)
	h.mu.Unlock()
	<-h.release
	h.mu.Lock()
	h.now--
	h.mu.Unlock()
}

func (*blockedHistory) Changed(string, []string) {}

// A client that opens file after file while the history is slow starts no
// work per read: the files wait in a queue of fixed length, one is kept at a
// time, and what does not fit is not kept.
func TestOpenedFilesWaitInABoundedQueue(t *testing.T) {
	h := &blockedHistory{release: make(chan struct{})}
	before := runtime.NumGoroutine()
	o := newOpened(h)
	kept := 0
	for i := range 5000 {
		if o.add("/work", fmt.Sprintf("f%d.txt", i)) {
			kept++
		}
	}
	if !o.add("/work", "f5.txt") {
		t.Error("a file already waiting was refused")
	}
	if grew := runtime.NumGoroutine() - before; grew > 2 {
		t.Errorf("5000 opened files started %d goroutines", grew)
	}
	if kept > maxOpenedWaiting+1 {
		t.Errorf("%d of 5000 files were queued, more than the %d that may wait", kept, maxOpenedWaiting)
	}
	close(h.release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		o.mu.Lock()
		n := len(o.waiting)
		o.mu.Unlock()
		if n == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	h.mu.Lock()
	most := h.max
	h.mu.Unlock()
	if most != 1 {
		t.Errorf("%d files were kept at once", most)
	}
	if !o.add("/work", "later.txt") {
		t.Error("a file opened once the queue drained was refused")
	}
}
