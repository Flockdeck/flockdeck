package term

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// maxBacklog is the most output held for a reader that has not taken it, on top
// of the replay it started with. A reader further behind is dropped, so that it
// never stalls the terminal or grows the host.
const maxBacklog = 4 << 20

// ErrLagged is what a Reader that fell too far behind fails with, or one whose
// Budget would not hold more. Attaching again starts it from the replay buffer.
var ErrLagged = errors.New("term: reader fell too far behind")

// trimWithin is how far into a full replay buffer its start is moved to the
// first line. A buffer that has wrapped starts at an arbitrary byte, which can
// be the middle of an escape sequence or a character; a terminal shows those
// as stray text.
const trimWithin = 4 << 10

// A remote reader starts with at most the last remoteReplay bytes, from a
// line start, after a line saying earlier output was left out: the whole
// replay is 4 s of a 1 Mbit link before the terminal shows what is live.
const remoteReplay = 64 << 10

// notLoaded starts a remote reader's replay when earlier output was left out.
const notLoaded = "\x1b[2m[Earlier output not loaded]\x1b[0m\r\n"

// A remote reader that falls more than skipBehind behind is given
// the latest output in place of what it has not taken: the terminal reset,
// then the last skipTail bytes from a line start. Over the relay a link of
// 1 Mbit carries about 125 KB a second, and a build can print several times
// that; a viewer that kept every byte would fall further behind for as long
// as the build ran.
const (
	skipBehind = 128 << 10
	skipTail   = 16 << 10
)

// skipped starts what a reader that skipped ahead is given.
const skipped = "\x1bc\x1b[2m[Skipped ahead to the latest output]\x1b[0m\r\n"

// budgetStep is the least a Reader asks its Budget for at a time.
const budgetStep = 256 << 10

// Budget counts the bytes a Reader holds against the memory of its connection,
// as api.Conn.Reserve does. It refuses with an error when there is no room.
type Budget func(n int64) (release func(), err error)

// ringStart is the least room a ring takes once written to. It doubles from
// there up to its size, so that a terminal that has written little holds
// little.
const ringStart = 4 << 10

// ring keeps the last size bytes written to it.
type ring struct {
	buf  []byte
	size int
	next int
	full bool
}

func newRing(size int) ring { return ring{size: size} }

func (r *ring) write(p []byte) {
	if !r.full {
		if n := len(r.buf) + len(p); n < r.size {
			r.grow(n)
			r.buf = append(r.buf, p...)
			r.next = len(r.buf)
			return
		}
		held := r.buf
		r.buf, r.next, r.full = make([]byte, r.size), 0, true
		r.write(held)
	}
	if len(p) >= len(r.buf) {
		copy(r.buf, p[len(p)-len(r.buf):])
		r.next = 0
		return
	}
	n := copy(r.buf[r.next:], p)
	copy(r.buf, p[n:])
	r.next = (r.next + len(p)) % len(r.buf)
}

// grow makes room for n bytes in a ring that has not wrapped, doubling.
func (r *ring) grow(n int) {
	if n <= cap(r.buf) {
		return
	}
	c := max(2*cap(r.buf), ringStart)
	for c < n {
		c *= 2
	}
	r.buf = append(make([]byte, 0, min(c, r.size)), r.buf...)
}

func (r *ring) len() int {
	if r.full {
		return len(r.buf)
	}
	return r.next
}

// skip is how much of the oldest output a replay leaves out: up to and with
// the first line break in its first trimWithin bytes, once the buffer has
// wrapped. Nothing when it has not, or when there is no line break there.
func (r *ring) skip() int {
	if !r.full {
		return 0
	}
	for i := range min(trimWithin, len(r.buf)) {
		if r.buf[(r.next+i)%len(r.buf)] == '\n' {
			return i + 1
		}
	}
	return 0
}

// replay is what a new reader starts with: bytes without what skip leaves out.
func (r *ring) replay() []byte { return r.bytes()[r.skip():] }

// tail is at most the last n bytes of the replay, from the first line start
// in them when it is cut, and whether it was.
func (r *ring) tail(n int) ([]byte, bool) {
	b := r.replay()
	if len(b) <= n {
		return b, false
	}
	b = b[len(b)-n:]
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[i+1:]
	}
	return b, true
}

// remoteStart is what a remote reader starts with.
func (r *ring) remoteStart() []byte {
	b, cut := r.tail(remoteReplay)
	if !cut {
		return b
	}
	return append([]byte(notLoaded), b...)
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
		next := len(r.pending) + len(p)
		switch {
		case r.remote && next > skipBehind:
			tail, _ := o.replay.tail(skipTail)
			latest := append([]byte(skipped), tail...)
			if r.hold(len(latest)) {
				r.pending = latest
				break
			}
			fallthrough
		case next > maxBacklog || !r.hold(next):
			r.pending, r.err = nil, ErrLagged
			delete(o.readers, r)
		default:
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

// attach adds a reader, which starts with the replay, and returns the replay's
// length. With a budget, what the reader holds is counted against it from the
// start, and an error is the budget's. A remote reader starts with a shorter
// replay, and is given the latest output when it falls far behind, where
// another fails with ErrLagged.
func (o *output) attach(budget Budget, remote bool) (*Reader, int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	start := o.replay.replay()
	if remote {
		start = o.replay.remoteStart()
	}
	r := &Reader{out: o, pending: start, ready: make(chan struct{}, 1), budget: budget, remote: remote}
	if !r.hold(len(r.pending)) {
		return nil, 0, r.refused
	}
	o.add(r)
	return r, len(r.pending), nil
}

// follow adds a reader that starts with the output that comes next. It holds
// nothing yet, so its budget cannot refuse it.
func (o *output) follow(budget Budget) *Reader {
	o.mu.Lock()
	defer o.mu.Unlock()
	r := &Reader{out: o, ready: make(chan struct{}, 1), budget: budget}
	o.add(r)
	return r
}

// add makes r a reader of what is published next, or ends it at once when the
// output has ended. The caller holds o.mu.
func (o *output) add(r *Reader) {
	if o.ended {
		r.err = io.EOF
	} else {
		o.readers[r] = struct{}{}
	}
}

// Reader is one reader of a terminal's output: first the replay buffer, then
// what follows. It is for use by one goroutine; Close may be called from any.
type Reader struct {
	out     *output
	pending []byte // guarded by out.mu
	err     error  // guarded by out.mu
	ready   chan struct{}

	// What is counted against the budget, guarded by out.mu. A nil budget
	// counts nothing.
	budget  Budget
	held    int64
	release []func()
	given   func() // gives back what the last Next returned
	refused error  // why the budget last said no

	paced  time.Time // when NextPaced last gave output
	remote bool      // a remote device's: see remoteReplay and skipBehind
}

// hold makes sure n bytes are counted, asking the budget for more in steps.
// It is false when the budget has no room. The caller holds out.mu.
func (r *Reader) hold(n int) bool {
	if r.budget == nil || int64(n) <= r.held {
		return true
	}
	ask := max(int64(n)-r.held, budgetStep)
	rel, err := r.budget(ask)
	if err != nil {
		r.refused = err
		return false
	}
	r.held += ask
	r.release = append(r.release, rel)
	return true
}

// unhold gives back what is counted. The caller holds out.mu; the returned
// function is run after it is let go.
func (r *Reader) unhold() func() {
	rel := r.release
	r.release, r.held = nil, 0
	return func() {
		for _, f := range rel {
			f()
		}
	}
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
		// What the last call returned has been written by now. What this
		// one returns stays counted until the next call, or Close.
		done := r.given
		r.given = nil
		if len(p) > 0 {
			r.given = r.unhold()
		}
		r.out.mu.Unlock()
		if done != nil {
			done()
		}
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

// outputEvery is how often NextPaced gives output at most. The first after a
// quiet spell is given at once, so an echo is not held; what a busy terminal
// prints meanwhile is given together. Each piece given costs a frame, a
// write to the terminal on screen and, over the relay, at least 1 KiB.
const outputEvery = 16 * time.Millisecond

// NextPaced is Next, given at most once every outputEvery.
func (r *Reader) NextPaced(ctx context.Context) ([]byte, error) {
	if wait := r.pause(time.Now()); wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		}
	}
	p, err := r.Next(ctx)
	r.paced = time.Now()
	return p, err
}

// pause is how long NextPaced, called at now, waits before it gives output:
// nothing once outputEvery has passed since it last gave any.
func (r *Reader) pause(now time.Time) time.Duration {
	return outputEvery - now.Sub(r.paced)
}

// Close stops the Reader.
func (r *Reader) Close() {
	r.out.mu.Lock()
	delete(r.out.readers, r)
	r.pending, r.err = nil, io.EOF
	held, given := r.unhold(), r.given
	r.given = nil
	r.wake()
	r.out.mu.Unlock()
	held()
	if given != nil {
		given()
	}
}
