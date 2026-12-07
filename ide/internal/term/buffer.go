package term

import (
	"context"
	"errors"
	"io"
	"sync"
)

// maxBacklog is the most output held for a reader that has not taken it, on top
// of the replay it started with. A reader further behind is dropped, so that it
// never stalls the terminal or grows the host.
const maxBacklog = 4 << 20

// ErrLagged is what a Reader that fell too far behind fails with. Attaching
// again starts it from the replay buffer.
var ErrLagged = errors.New("term: reader fell too far behind")

// ring keeps the last len(buf) bytes written to it.
type ring struct {
	buf  []byte
	next int
	full bool
}

func (r *ring) write(p []byte) {
	if len(p) >= len(r.buf) {
		copy(r.buf, p[len(p)-len(r.buf):])
		r.next, r.full = 0, true
		return
	}
	n := copy(r.buf[r.next:], p)
	copy(r.buf, p[n:])
	if r.next+len(p) >= len(r.buf) {
		r.full = true
	}
	r.next = (r.next + len(p)) % len(r.buf)
}

func (r *ring) len() int {
	if r.full {
		return len(r.buf)
	}
	return r.next
}

// bytes returns a copy of what is held, oldest first.
func (r *ring) bytes() []byte {
	if !r.full {
		return append([]byte(nil), r.buf[:r.next]...)
	}
	return append(append([]byte(nil), r.buf[r.next:]...), r.buf[:r.next]...)
}

// output is a terminal's replay buffer and its readers.
type output struct {
	mu      sync.Mutex
	replay  ring
	readers map[*Reader]struct{}
	ended   bool
}

func (o *output) publish(p []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.ended {
		return
	}
	o.replay.write(p)
	for r := range o.readers {
		if len(r.pending)+len(p) > maxBacklog {
			r.pending, r.err = nil, ErrLagged
			delete(o.readers, r)
		} else {
			r.pending = append(r.pending, p...)
		}
		r.wake()
	}
}

func (o *output) end() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ended = true
	for r := range o.readers {
		r.err = io.EOF
		r.wake()
	}
	clear(o.readers)
}

func (o *output) attach() *Reader {
	o.mu.Lock()
	defer o.mu.Unlock()
	r := &Reader{out: o, pending: o.replay.bytes(), ready: make(chan struct{}, 1)}
	if o.ended {
		r.err = io.EOF
	} else {
		o.readers[r] = struct{}{}
	}
	return r
}

// Reader is one reader of a terminal's output: first the replay buffer, then
// what follows. It is for use by one goroutine; Close may be called from any.
type Reader struct {
	out     *output
	pending []byte // guarded by out.mu
	err     error  // guarded by out.mu
	ready   chan struct{}
}

func (r *Reader) wake() {
	select {
	case r.ready <- struct{}{}:
	default:
	}
}

// Next returns the output not yet taken, waiting for some. It fails with io.EOF
// once the terminal's output has ended or the Reader is closed, with ErrLagged
// when the Reader fell behind, and with ctx's error when ctx ends.
func (r *Reader) Next(ctx context.Context) ([]byte, error) {
	for {
		r.out.mu.Lock()
		p, err := r.pending, r.err
		r.pending = nil
		r.out.mu.Unlock()
		if len(p) > 0 {
			return p, nil
		}
		if err != nil {
			return nil, err
		}
		select {
		case <-r.ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Close stops the Reader.
func (r *Reader) Close() {
	r.out.mu.Lock()
	defer r.out.mu.Unlock()
	delete(r.out.readers, r)
	r.pending, r.err = nil, io.EOF
	r.wake()
}
