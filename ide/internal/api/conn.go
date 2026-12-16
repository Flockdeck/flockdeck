package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

const (
	// maxQueuedControl is how much unsent JSON a connection may hold before a
	// client that has stopped reading is dropped. It lists again on reconnect.
	maxQueuedControl = 8 << 20
	maxStreams       = 128
	maxInFlight      = 64
	maxOrdered       = 1024
	// maxQueuedData is how much unsent stream data a connection may hold. A
	// stream's Write waits for room.
	maxQueuedData = 4 << 20
)

// helloWait is how long a connection may go without saying hello. A client
// says it as it connects; one that has not by then holds a connection the
// host and the relay count against their limits for nothing.
var helloWait = 30 * time.Second

// What requests and streams hold in memory for a client, by Reserve. Watch
// connections together may take only part of the host's, so that they cannot
// shut an Owner out.
const (
	maxHeldPerConn = 96 << 20
	maxHeld        = 384 << 20
	maxHeldWatch   = 192 << 20
)

// Conn is one client's connection.
type Conn struct {
	srv     *Server
	t       Transport
	role    proto.Role
	ctx     context.Context
	cancel  context.CancelFunc
	greeted atomic.Bool
	// events guards wants and unsent.
	events sync.Mutex
	// wants is the events the client named with events.want; nil, every one.
	wants map[string]bool
	// unsent is the events not sent lately, the oldest first, for an
	// events.want that names them.
	unsent    []heldEvent
	unsentLen int
	// dropping is set once drop has started closing the socket.
	dropping atomic.Bool

	mu         sync.Mutex
	control    [][]byte // encoded frames, sent before any data
	controlLen int
	data       []queued
	dataLen    int           // reserved by room, at most maxQueuedData
	space      chan struct{} // closed when dataLen falls; nil with nobody waiting
	wake       chan struct{}
	streams    map[uint32]*Stream
	nextStream uint32

	held int64 // guarded by srv.mu

	// sent is the last large answer sent for each method and params, for a
	// patch from it to the next.
	sent sentAnswers

	work sync.WaitGroup
}

type queued struct {
	msg []byte
	n   int // bytes counted in dataLen
}

// Reserve counts n bytes that are about to be held for this client. release
// gives them back and may be called more than once.
func (c *Conn) Reserve(n int64) (release func(), err error) {
	s := c.srv
	watch := c.role != proto.RoleOwner
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.held+n > maxHeldPerConn || s.held+n > maxHeld || watch && s.heldWatch+n > maxHeldWatch {
		return nil, Errorf(proto.CodeUnavailable, "too much is waiting to be received; try again shortly")
	}
	add := func(n int64) {
		c.held += n
		s.held += n
		if watch {
			s.heldWatch += n
		}
	}
	add(n)
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		add(-n)
	}), nil
}

// room waits until n more bytes of stream data may be queued, or ctx ends.
func (c *Conn) room(ctx context.Context, n int) bool {
	for {
		c.mu.Lock()
		if c.dataLen+n <= maxQueuedData {
			c.dataLen += n
			c.mu.Unlock()
			return true
		}
		if c.space == nil {
			c.space = make(chan struct{})
		}
		space := c.space
		c.mu.Unlock()
		select {
		case <-space:
		case <-ctx.Done():
			return false
		}
	}
}

var errClosed = errors.New("api: connection closed")

// ServeConn speaks the protocol on t with the given role until the client goes
// or ctx is cancelled, which is how a revoked device is dropped.
func (s *Server) ServeConn(ctx context.Context, t Transport, role proto.Role) error {
	ctx, cancel := context.WithCancel(ctx)
	c := &Conn{
		srv: s, t: t, role: role, ctx: ctx, cancel: cancel,
		wake:    make(chan struct{}, 1),
		streams: map[uint32]*Stream{},
	}
	s.mu.Lock()
	if len(s.conns) == 0 {
		close(s.present)
	}
	s.conns[c] = struct{}{}
	s.mu.Unlock()

	unheard := time.AfterFunc(helloWait, func() {
		if !c.greeted.Load() {
			c.drop()
		}
	})
	defer unheard.Stop()

	ordered := make(chan func(), maxOrdered)
	c.work.Add(2)
	go func() {
		defer c.dropOnPanic("a connection's writer")
		defer c.work.Done()
		c.write()
	}()
	go func() {
		defer c.dropOnPanic("a connection's event loop")
		defer c.work.Done()
		for {
			select {
			case f := <-ordered:
				// select picks at random when both are ready.
				if ctx.Err() != nil {
					return
				}
				f()
			case <-ctx.Done():
				return
			}
		}
	}()

	err := c.read(ordered)

	cancel()
	_ = t.Close()
	s.mu.Lock()
	delete(s.conns, c)
	if len(s.conns) == 0 {
		s.present = make(chan struct{})
	}
	s.mu.Unlock()
	c.mu.Lock()
	streams := make([]*Stream, 0, len(c.streams))
	for _, st := range c.streams {
		streams = append(streams, st)
	}
	c.mu.Unlock()
	for _, st := range streams {
		st.abort(errClosed)
	}
	c.work.Wait()
	return err
}

// Role is what this connection may do.
func (c *Conn) Role() proto.Role { return c.role }

// Remote is whether the connection is a remote device's, over the relay, as
// its Transport says with a Remote method.
func (c *Conn) Remote() bool {
	r, ok := c.t.(interface{ Remote() bool })
	return ok && r.Remote()
}

// Context ends when the connection does.
func (c *Conn) Context() context.Context { return c.ctx }

// maxBatch bounds what one write to a batching transport takes.
const maxBatch = 64 << 10

// WritesAll is a transport that can send several messages in one write, as a
// tunnel does, where each write is a relay message.
type WritesAll interface {
	WriteAll(ctx context.Context, msgs [][]byte) error
}

func (c *Conn) write() {
	batch, _ := c.t.(WritesAll)
	for {
		msgs := c.next(batch != nil)
		if msgs == nil {
			select {
			case <-c.wake:
				continue
			case <-c.ctx.Done():
				return
			}
		}
		var err error
		if len(msgs) == 1 {
			err = c.t.Write(c.ctx, msgs[0])
		} else {
			err = batch.WriteAll(c.ctx, msgs)
		}
		if err != nil {
			c.drop()
			return
		}
	}
}

// next takes the next message to write, control frames first, or with many
// those queued up to maxBatch.
func (c *Conn) next(many bool) [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	var msgs [][]byte
	size := 0
	for size < maxBatch && (many || len(msgs) == 0) {
		var msg []byte
		switch {
		case len(c.control) > 0:
			msg, c.control = c.control[0], c.control[1:]
			c.controlLen -= len(msg)
		case len(c.data) > 0:
			msg = c.data[0].msg
			c.dataLen -= c.data[0].n
			c.data = c.data[1:]
			if c.space != nil {
				close(c.space)
				c.space = nil
			}
		default:
			return msgs
		}
		msgs = append(msgs, msg)
		size += len(msg)
	}
	return msgs
}

// drop ends the connection without waiting for its socket to close: a
// broadcast can be made under its caller's lock, and closing can wait on a
// slow peer.
func (c *Conn) drop() {
	c.cancel()
	if c.dropping.CompareAndSwap(false, true) {
		go func() { _ = c.t.Close() }()
	}
}

func (c *Conn) queue(msg []byte, control bool, n int) {
	c.mu.Lock()
	if control {
		c.control = append(c.control, msg)
		c.controlLen += len(msg)
	} else {
		c.data = append(c.data, queued{msg, n})
	}
	full := c.controlLen > maxQueuedControl
	c.mu.Unlock()
	if full {
		c.drop()
		return
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Conn) sendControl(payload []byte) {
	msg, err := proto.Frame{Type: proto.FrameControl, Payload: payload}.Encode()
	if err != nil {
		c.srv.opts.Log.Printf("api: %v", err)
		return
	}
	c.queue(msg, true, 0)
}

// sendFrame queues a stream frame behind the stream's earlier ones. Window
// frames overtake data so that one busy direction cannot starve the other.
func (c *Conn) sendFrame(f proto.Frame) {
	msg, err := f.Encode()
	if err != nil {
		c.srv.opts.Log.Printf("api: %v", err)
		return
	}
	n := 0
	if f.Type == proto.FrameData {
		n = len(f.Payload)
	}
	c.queue(msg, f.Type == proto.FrameWindow, n)
}

func (c *Conn) read(ordered chan<- func()) error {
	inFlight := make(chan struct{}, maxInFlight)
	for {
		b, err := c.t.Read(c.ctx)
		if err != nil {
			return err
		}
		f, err := proto.Decode(b)
		if err != nil {
			return err
		}
		if f.Type != proto.FrameControl {
			if err := c.stream(f); err != nil {
				return err
			}
			continue
		}
		var req proto.Request
		if err := json.Unmarshal(f.Payload, &req); err != nil || req.ID == 0 || req.Method == "" {
			return errors.New("api: bad request")
		}
		switch req.Method {
		case "hello":
			c.hello(req)
			continue
		case "events.want":
			// Here, so that the requests after it see it.
			c.want(req)
			continue
		}
		r, err := c.route(req.Method)
		if err != nil {
			c.respond(req.ID, nil, err, nil, asked{})
			continue
		}
		if r.ordered {
			select {
			case ordered <- func() { c.run(req, r.h) }:
			default:
				return errors.New("api: too many requests waiting")
			}
			continue
		}
		select {
		case inFlight <- struct{}{}:
		default:
			// Refused rather than waited for: waiting here would stop the
			// window frames the running handlers may need.
			c.respond(req.ID, nil, Errorf(proto.CodeUnavailable, "too many requests at once"), nil, asked{})
			continue
		}
		c.work.Add(1)
		go func() {
			defer c.dropOnPanic("answering a request")
			defer c.work.Done()
			defer func() { <-inFlight }()
			c.run(req, r.h)
		}()
	}
}

func (c *Conn) route(method string) (route, error) {
	m, ok := c.srv.methods[method]
	if !ok {
		return route{}, Errorf(proto.CodeInvalid, "unknown method")
	}
	if !c.greeted.Load() {
		return route{}, Errorf(proto.CodeInvalid, "say hello first")
	}
	if !c.role.Allows(m.Need) {
		if f := c.srv.opts.OnForbidden; f != nil {
			f(c.role, method)
		}
		return route{}, WatchOnly("this device can only watch")
	}
	c.srv.mu.Lock()
	r, ok := c.srv.routes[method]
	c.srv.mu.Unlock()
	if !ok {
		return route{}, Errorf(proto.CodeUnavailable, "not in this version")
	}
	return r, nil
}

func (c *Conn) hello(req proto.Request) {
	var p proto.HelloParams
	if err := json.Unmarshal(req.Params, &p); err != nil || p.Major != proto.Major {
		c.respond(req.ID, nil, Errorf(proto.CodeInvalid, "reload the page to update it"), nil, asked{})
		return
	}
	o := c.srv.opts
	c.respond(req.ID, proto.HelloResult{
		Major: proto.Major, Minor: proto.Minor,
		Version: o.Version, Role: c.role, Machine: o.Machine,
	}, nil, nil, asked{})
	// After the answer is queued, so no event goes ahead of it.
	c.greeted.Store(true)
}

// maxWanted bounds the events a client may name.
const maxWanted = 256

// An event not sent is held this long, and up to this much, for an
// events.want that names it: a client names an event as it adds its first
// listener, and what the host sent meanwhile would otherwise be lost. A
// round trip over the relay is well under holdEvents.
const (
	holdEvents    = 10 * time.Second
	maxHeldEvents = 256 << 10
)

type heldEvent struct {
	at   time.Time
	name string
	msg  []byte
}

// want keeps the events the client reads, for Broadcast, and sends the unsent
// ones it now names before the answer, so that they come ahead of the
// answers to the requests after it.
func (c *Conn) want(req proto.Request) {
	var p proto.EventsWantParams
	if err := json.Unmarshal(req.Params, &p); err != nil || len(p.Events) > maxWanted {
		c.respond(req.ID, nil, Errorf(proto.CodeInvalid, "name at most %d events", maxWanted), nil, asked{})
		return
	}
	wants := make(map[string]bool, len(p.Events))
	for _, e := range p.Events {
		wants[e] = true
	}
	c.events.Lock()
	c.wants = wants
	c.dropUnsent(time.Now())
	kept := c.unsent[:0]
	for _, h := range c.unsent {
		if wants[h.name] {
			c.unsentLen -= len(h.msg)
			c.sendControl(h.msg)
		} else {
			kept = append(kept, h)
		}
	}
	c.unsent = kept
	c.events.Unlock()
	c.respond(req.ID, proto.Empty{}, nil, nil, asked{})
}

// event sends an event to the client if it reads it, and holds it if not.
func (c *Conn) event(name string, msg []byte) {
	c.events.Lock()
	defer c.events.Unlock()
	if c.wants == nil || c.wants[name] {
		c.sendControl(msg)
		return
	}
	now := time.Now()
	c.unsent = append(c.unsent, heldEvent{at: now, name: name, msg: msg})
	c.unsentLen += len(msg)
	c.dropUnsent(now)
}

// dropUnsent lets go of the unsent events past holdEvents or maxHeldEvents. The
// caller holds c.events.
func (c *Conn) dropUnsent(now time.Time) {
	i := 0
	for i < len(c.unsent) && (c.unsentLen > maxHeldEvents || now.Sub(c.unsent[i].at) > holdEvents) {
		c.unsentLen -= len(c.unsent[i].msg)
		i++
	}
	c.unsent = c.unsent[i:]
}

// call is what one request has opened and not yet announced.
type call struct{ start []*Stream }

type callKey struct{}

func (c *Conn) run(req proto.Request, h Handler) {
	// What had not started when the device was revoked never does.
	if c.ctx.Err() != nil {
		return
	}
	cl := &call{}
	var result any
	var err error
	func() {
		defer func() {
			if p := recover(); p != nil {
				err = c.internal(req.Method, fmt.Sprintf("panic: %v\n%s", p, debug.Stack()))
			}
		}()
		result, err = h(context.WithValue(c.ctx, callKey{}, cl), c, req.Params)
	}()
	if err != nil {
		err = c.coded(req.Method, err)
	}
	c.respond(req.ID, result, err, cl, asked{have: req.Have, key: req.Method + "\x00" + string(req.Params)})
}

// asked is what a request says of the answer the client holds: its digest,
// and the method and params it answered.
type asked struct{ have, key string }

// respond queues the answer and then lets the request's streams run, so that
// the client knows a stream's id before anything arrives on it. A large
// answer the client says it holds, by have, is not sent again, and one that
// differs from it a little is sent as a patch when this connection sent it.
func (c *Conn) respond(id uint64, result any, err error, cl *call, q asked) {
	resp := proto.Response{ID: id}
	if err == nil {
		raw, merr := json.Marshal(result)
		switch {
		case merr != nil:
			err = c.internal("response", merr)
		case len(raw) > proto.MaxControl-128:
			err = Errorf(proto.CodeTooLarge, "the answer is too large to send")
		case cl != nil && len(cl.start) == 0 && len(raw) >= proto.DigestFrom:
			resp.Digest = proto.Digest(raw)
			was := c.sent.swap(q.key, resp.Digest, raw)
			// What a device holds may have come on an earlier connection.
			earlier := string(c.role) + "\x00" + q.key + "\x00"
			if q.have != "" && was.digest != q.have {
				if e, ok := c.srv.earlier.get(earlier + q.have); ok {
					was = e
				}
			}
			c.srv.earlier.swap(earlier+resp.Digest, resp.Digest, raw)
			switch {
			case resp.Digest == q.have:
				resp.Same = true
			case q.have != "" && was.digest == q.have:
				if p, ok := makePatch(was.raw, raw); ok {
					if check, cerr := proto.CanonicalDigest(raw); cerr == nil {
						p.Check, resp.Patch = check, p
						break
					}
				}
				resp.Result = raw
			default:
				resp.Result = raw
			}
		default:
			resp.Result = raw
		}
	}
	if err != nil {
		resp.Error = c.coded("response", err)
	}
	msg, merr := json.Marshal(resp)
	if merr != nil {
		c.drop()
		return
	}
	c.sendControl(msg)
	if cl == nil {
		return
	}
	for _, st := range cl.start {
		if resp.Error != nil {
			st.abort(errClosed) // the client never heard of it
			c.forget(st.id)
			st.release()
			continue
		}
		c.work.Add(1)
		go func() {
			defer c.dropOnPanic("serving a stream")
			defer c.work.Done()
			st.serve()
		}()
	}
}

// coded is err as the client is told it: a coded error as it is, and any other
// as internal.
func (c *Conn) coded(what string, err error) *proto.Error {
	var coded *proto.Error
	if errors.As(err, &coded) {
		return coded
	}
	if DiskFull(err) {
		c.srv.opts.Log.Printf("api: %s: %v", what, err)
		return &proto.Error{Code: proto.CodeUnavailable, Message: DiskFullMessage}
	}
	if ReadOnly(err) {
		c.srv.opts.Log.Printf("api: %s: %v", what, err)
		return &proto.Error{Code: proto.CodeUnavailable, Message: ReadOnlyMessage}
	}
	return c.internal(what, err)
}

// DiskFullMessage is what a write the disk had no room for says, git's too.
// What was being written is still in the window, or still the old file on
// disk.
const DiskFullMessage = "the disk is full; free some space, then try again"

// ReadOnlyMessage is what a write to a disk that takes none says.
const ReadOnlyMessage = "the disk is read-only, so nothing could be saved on it"

// internal logs what went wrong and returns an error holding only the id to
// find it by.
func (c *Conn) internal(what string, cause any) *proto.Error {
	var b [4]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	c.srv.opts.Log.Printf("api: %s: error %s: %v", what, id, cause)
	return &proto.Error{Code: proto.CodeInternal, Message: "something went wrong", Detail: id}
}

// dropOnPanic, deferred first in a goroutine of the connection, recovers a
// panic in it and drops the connection. One whose writer or event loop has
// stopped would stay open and answer nothing; a dropped one the client
// connects again.
func (c *Conn) dropOnPanic(what string) {
	if p := recover(); p != nil {
		_ = guard.Recovered(what, p)
		c.drop()
	}
}
