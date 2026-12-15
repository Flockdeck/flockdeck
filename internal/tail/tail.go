// Package tail keeps the end of what a program writes, for an error message
// or a log line about how it ended.
package tail

import (
	"strings"
	"sync"
)

// Writer keeps the last Size bytes written to it. It is safe for a program's
// stdout and stderr to share.
type Writer struct {
	Size int
	mu   sync.Mutex
	buf  []byte
}

func (w *Writer) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, b...)
	if over := len(w.buf) - w.Size; over > 0 {
		w.buf = append(w.buf[:0], w.buf[over:]...)
	}
	return len(b), nil
}

// String is what is kept, without the space around it.
func (w *Writer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.TrimSpace(string(w.buf))
}
