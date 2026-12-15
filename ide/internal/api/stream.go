package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"sync"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Stream is a two-way byte stream of one connection. Read returns what the
// client sends and io.EOF when it closes its direction. Write blocks while the
// client's credit is used up.
type Stream struct {
	c      *Conn
	id     uint32
	f      func(*Stream) error
	done   []func() // run once f will not run again
	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	cond   *sync.Cond
	credit int    // bytes we may still send
	owed   int    // bytes the client may still send
	in     []byte // received and not yet read
	inDone bool   // the client closed its direction
	err    error  // set once the stream is over

	wmu sync.Mutex // one writer at a time
}

var errReset = errors.New("api: the client reset the stream")

// Stream opens a stream for the result of the request ctx belongs to, and
// returns its id. f runs in its own goroutine after the response has been
// queued. When f returns nil the host's direction is closed; when it returns an
// error the stream is reset with it. The stream is over once f returns, so a
// function that expects bytes from the client reads them all first. f must stop
// when s.Context ends. done runs when the stream is over, whether or not f ran;
// when Stream fails it is the caller's to run.
func (c *Conn) Stream(ctx context.Context, f func(s *Stream) error, done ...func()) (uint32, error) {
	cl, ok := ctx.Value(callKey{}).(*call)
	if !ok {
		return 0, errors.New("api: a stream needs the request's context")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// ServeConn ends the connection's context before it aborts the streams it
	// holds, under c.mu: a stream opened after that would never be aborted,
	// and a Read in it would wait, and keep the connection, for ever.
	if c.ctx.Err() != nil {
		return 0, errClosed
	}
	if len(c.streams) >= maxStreams {
		return 0, Errorf(proto.CodeUnavailable, "too many streams are open")
	}
	for {
		c.nextStream++
		if _, used := c.streams[c.nextStream]; !used && c.nextStream != 0 {
			break
		}
	}
	st := &Stream{c: c, id: c.nextStream, f: f, done: done, credit: proto.StreamWindow, owed: proto.StreamWindow}
	st.cond = sync.NewCond(&st.mu)
	st.ctx, st.cancel = context.WithCancel(c.ctx)
	c.streams[st.id] = st
	cl.start = append(cl.start, st)
	return st.id, nil
}

// Context ends when the client resets the stream or the connection goes.
func (s *Stream) Context() context.Context { return s.ctx }

// serve runs the stream's function and ends our direction.
func (s *Stream) serve() {
	defer s.release()
	var err error
	func() {
		defer func() {
			if p := recover(); p != nil {
				err = s.c.internal("stream", fmt.Sprintf("panic: %v\n%s", p, debug.Stack()))
			}
		}()
		err = s.f(s)
	}()
	s.mu.Lock()
	over := s.err != nil
	s.mu.Unlock()
	if !over {
		if err == nil {
			s.c.sendFrame(proto.Frame{Type: proto.FrameClose, Stream: s.id})
		} else {
			raw, _ := json.Marshal(s.c.coded("stream", err))
			s.c.sendFrame(proto.Frame{Type: proto.FrameReset, Stream: s.id, Payload: raw})
		}
	}
	s.abort(errClosed)
	s.c.forget(s.id)
}

func (s *Stream) release() {
	for _, f := range s.done {
		f()
	}
}

func (c *Conn) forget(id uint32) {
	c.mu.Lock()
	delete(c.streams, id)
	c.mu.Unlock()
}

// abort ends the stream without telling the client.
func (s *Stream) abort(err error) {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
		s.in = nil
	}
	s.mu.Unlock()
	s.cancel()
	s.cond.Broadcast()
}

// Narrow keeps at most n bytes, and at least a frame, unanswered by the
// client, where the window allows proto.StreamWindow: over a slow link what
// is in flight is how far behind the client is. Call it before the first
// Write. The client gives back credit only for what it was sent, so the
// stream stays at n.
func (s *Stream) Narrow(n int) {
	s.mu.Lock()
	s.credit -= proto.StreamWindow - max(n, proto.MaxData)
	s.mu.Unlock()
}

// Write sends p as data frames.
func (s *Stream) Write(p []byte) (int, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	sent := 0
	for len(p) > 0 {
		s.mu.Lock()
		for s.err == nil && s.credit <= 0 {
			s.cond.Wait()
		}
		if s.err != nil {
			s.mu.Unlock()
			return sent, s.err
		}
		n := min(len(p), s.credit, proto.MaxData)
		s.credit -= n
		s.mu.Unlock()
		if !s.c.room(s.ctx, n) {
			return sent, errClosed
		}
		s.c.sendFrame(proto.Frame{Type: proto.FrameData, Stream: s.id, Payload: p[:n]})
		p = p[n:]
		sent += n
	}
	return sent, nil
}

// Read returns what the client sent, and gives it back its credit.
func (s *Stream) Read(p []byte) (int, error) {
	s.mu.Lock()
	for s.err == nil && len(s.in) == 0 && !s.inDone {
		s.cond.Wait()
	}
	if s.err != nil {
		err := s.err
		s.mu.Unlock()
		return 0, err
	}
	if len(s.in) == 0 {
		s.mu.Unlock()
		return 0, io.EOF
	}
	n := copy(p, s.in)
	s.in = s.in[n:]
	s.owed += n
	open := !s.inDone
	s.mu.Unlock()
	if open && n > 0 {
		s.c.sendFrame(proto.Window(s.id, uint32(n)))
	}
	return n, nil
}

// stream applies a stream frame from the client. A frame for a stream that is
// over is ignored: it may have crossed our close.
func (c *Conn) stream(f proto.Frame) error {
	c.mu.Lock()
	s := c.streams[f.Stream]
	c.mu.Unlock()
	if s == nil {
		return nil
	}
	if f.Type == proto.FrameReset {
		s.abort(errReset)
		return nil
	}
	s.mu.Lock()
	defer s.cond.Broadcast()
	defer s.mu.Unlock()
	switch f.Type {
	case proto.FrameData:
		if len(f.Payload) > s.owed || s.inDone {
			return errors.New("api: data beyond the stream's credit or after its close")
		}
		s.owed -= len(f.Payload)
		if s.err == nil {
			s.in = append(s.in, f.Payload...)
		}
	case proto.FrameWindow:
		n := int(f.Credit())
		if n < 0 || n > proto.StreamWindow-s.credit {
			return errors.New("api: more credit than was used")
		}
		s.credit += n
	case proto.FrameClose:
		s.inDone = true
	}
	return nil
}
