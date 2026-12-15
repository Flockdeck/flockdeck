package files

import (
	"context"
	"sync"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// maxOpenedWaiting is how many opened files may wait to be kept at once.
const maxOpenedWaiting = 256

// opened keeps each file a client opens, one at a time in the background. A
// read must not wait on the history, and must not start work of its own
// either: a watch client reading in a loop would start a git and a goroutine
// per read. A file already waiting is not queued again, and one opened while
// the queue is full is not kept.
type opened struct {
	h       recorder
	mu      sync.Mutex
	waiting map[[2]string]bool
	queue   chan [2]string
}

// recorder is the part of local history that opening a file needs.
type recorder interface {
	Record(dir, rel string, by proto.HistoryAuthor)
}

func newOpened(h recorder) *opened {
	o := &opened{h: h, waiting: map[[2]string]bool{}, queue: make(chan [2]string, maxOpenedWaiting)}
	go guard.Loop(context.Background(), "recording opened files", func(context.Context) { o.run() })
	return o
}

// add asks for rel in dir to be kept, and says whether it will be.
func (o *opened) add(dir, rel string) bool {
	k := [2]string{dir, rel}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.waiting[k] {
		return true
	}
	select {
	case o.queue <- k:
		o.waiting[k] = true
		return true
	default:
		return false
	}
}

func (o *opened) run() {
	for k := range o.queue {
		o.mu.Lock()
		delete(o.waiting, k)
		o.mu.Unlock()
		o.h.Record(k[0], k[1], proto.HistoryAuthor{})
	}
}
