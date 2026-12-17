// Package apitest is a client of an api.Server held in memory, for the tests of
// the packages that register methods on one.
package apitest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Client is one connection. It gives no stream credit, and it is not safe for
// concurrent use.
type Client struct {
	// OnFrame, when set, sees every frame as it is read.
	OnFrame func(proto.Frame)
	// Faults is set by a test that means a call to fail as a fault of the
	// host's. Otherwise an internal error fails the test: the person reads
	// it as "something went wrong", which is right only for a fault.
	Faults bool

	t       testing.TB
	ctx     context.Context
	in, out chan []byte
	id      uint64
}

// Connect serves a connection on srv, with base as its context, and says hello.
// It is closed when the test ends.
func Connect(t testing.TB, srv *api.Server, base context.Context, role proto.Role) *Client {
	t.Helper()
	ctx, cancel := context.WithCancel(base)
	c := &Client{t: t, ctx: ctx, in: make(chan []byte), out: make(chan []byte, 4096)}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.ServeConn(ctx, conn{c}, role)
	}()
	t.Cleanup(func() { cancel(); <-served })
	if e := c.Call("hello", proto.HelloParams{Major: proto.Major}, nil); e != nil {
		t.Fatal(e)
	}
	return c
}

// Next returns the next frame the host sends.
func (c *Client) Next() proto.Frame {
	c.t.Helper()
	select {
	case b := <-c.out:
		f, err := proto.Decode(b)
		if err != nil {
			c.t.Fatal(err)
		}
		if c.OnFrame != nil {
			c.OnFrame(f)
		}
		return f
	case <-c.giveUp():
		c.t.Fatal("the host sent nothing before the test's deadline")
		return proto.Frame{}
	}
}

// giveUp is when a wait for the host ends without it: shortly before the
// test binary's own deadline, so that the test fails with what it waited
// for rather than in the timeout's panic, or never when there is none. A
// host that answers late is still answering. A fixed wait failed tests whose
// calls take tens of seconds on a busy machine, as a call that starts many
// git processes does.
func (c *Client) giveUp() <-chan time.Time {
	if t, ok := c.t.(interface{ Deadline() (time.Time, bool) }); ok {
		if at, ok := t.Deadline(); ok {
			return time.After(time.Until(at) - deadlineMargin)
		}
	}
	return nil
}

// deadlineMargin leaves the failure time to be reported before the test
// binary stops.
const deadlineMargin = 10 * time.Second

// Call calls a method and returns its error. A result is decoded into result
// when the call succeeds and result is not nil.
func (c *Client) Call(method string, params, result any) *proto.Error {
	c.t.Helper()
	c.id++
	raw, err := json.Marshal(params)
	if err != nil {
		c.t.Fatal(err)
	}
	body, err := json.Marshal(proto.Request{ID: c.id, Method: method, Params: raw})
	if err != nil {
		c.t.Fatal(err)
	}
	frame, err := proto.Frame{Type: proto.FrameControl, Payload: body}.Encode()
	if err != nil {
		c.t.Fatal(err)
	}
	select {
	case c.in <- frame:
	case <-c.giveUp():
		c.t.Fatal("the host read nothing before the test's deadline")
	}
	for {
		f := c.Next()
		var r proto.Response
		if f.Type != proto.FrameControl || json.Unmarshal(f.Payload, &r) != nil || r.ID != c.id {
			continue
		}
		if r.Error != nil && r.Error.Code == proto.CodeInternal && !c.Faults {
			c.t.Errorf("%s: %+v reaches the person as %q; code what they can act on with api.Errorf, or set Faults if the test means a fault", method, r.Error, r.Error.Message)
		}
		if r.Error == nil && result != nil {
			if err := json.Unmarshal(r.Result, result); err != nil {
				c.t.Fatal(err)
			}
		}
		return r.Error
	}
}

// conn is the host's end.
type conn struct{ c *Client }

func (h conn) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-h.c.in:
		return b, nil
	case <-h.c.ctx.Done():
	case <-ctx.Done():
	}
	return nil, io.EOF
}

func (h conn) Write(ctx context.Context, b []byte) error {
	select {
	case h.c.out <- b:
		return nil
	case <-h.c.ctx.Done():
	case <-ctx.Done():
	}
	return io.EOF
}

func (h conn) Close() error { return nil }

// CodeOf is the code of the *proto.Error in err's chain, or empty.
func CodeOf(err error) proto.Code {
	var e *proto.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}
