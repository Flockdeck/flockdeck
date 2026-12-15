package api

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A revoke ends the context: what was still queued must not run.
func TestQueuedOrderedRequestsDoNotRunAfterTheConnectionEnds(t *testing.T) {
	for range 20 {
		s := New(Options{})
		started, release := make(chan struct{}, 1), make(chan struct{})
		var ran atomic.Int32
		s.HandleOrdered("term.input", Func(func(context.Context, *Conn, proto.Empty) (proto.Empty, error) {
			if ran.Add(1) == 1 {
				started <- struct{}{}
				<-release
			}
			return proto.Empty{}, nil
		}))
		s.Handle("projects.list", Func(func(context.Context, *Conn, proto.Empty) (proto.Empty, error) {
			return proto.Empty{}, nil
		}))
		ctx, revoke := context.WithCancel(context.Background())
		p := &pipe{in: make(chan []byte), out: make(chan []byte, 64)}
		p.done, p.close = context.WithCancel(context.Background())
		served := make(chan struct{})
		go func() { defer close(served); _ = s.ServeConn(ctx, p, proto.RoleOwner) }()
		c := &client{t: t, send: func(b []byte) { p.in <- b }}
		c.request("hello", proto.HelloParams{Major: proto.Major})
		for range 6 {
			c.request("term.input", proto.Empty{})
		}
		<-started
		c.request("projects.list", proto.Empty{}) // the others are queued once this is read
		revoke()
		close(release)
		select {
		case <-served:
		case <-time.After(5 * time.Second):
			t.Fatal("the connection did not finish")
		}
		p.close()
		if n := ran.Load(); n != 1 {
			t.Fatalf("%d ordered requests ran, want the 1 that had started", n)
		}
	}
}

// A client that takes nothing must not make the host queue without end.
func TestDataQueuedForASlowClientIsBounded(t *testing.T) {
	s := New(Options{})
	var written atomic.Int64
	s.Handle("files.read", Func(func(ctx context.Context, c *Conn, _ proto.Empty) (proto.StreamResult, error) {
		id, err := c.Stream(ctx, func(st *Stream) error {
			chunk := make([]byte, proto.MaxData)
			for range proto.StreamWindow / proto.MaxData {
				if _, err := st.Write(chunk); err != nil {
					return nil
				}
				written.Add(int64(len(chunk)))
			}
			return nil
		})
		return proto.StreamResult{Stream: id}, err
	}))
	p := &pipe{in: make(chan []byte), out: make(chan []byte)} // nothing reads out
	p.done, p.close = context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { defer close(served); _ = s.ServeConn(context.Background(), p, proto.RoleWatch) }()
	defer func() { p.close(); <-served }()
	c := &client{t: t, send: func(b []byte) { p.in <- b }}
	c.request("hello", proto.HelloParams{Major: proto.Major})
	for range 100 {
		c.request("files.read", proto.Empty{})
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if n := written.Load(); n > 6<<20 {
		t.Fatalf("%d MiB queued for a client that reads nothing", n>>20)
	}
}

// A connection that never says hello is closed; one that has said it stays,
// however quiet it is after.
func TestAConnectionThatNeverSaysHelloIsClosed(t *testing.T) {
	was := helloWait
	helloWait = 100 * time.Millisecond
	t.Cleanup(func() { helloWait = was })
	s := New(Options{})
	serve := func() (*pipe, chan struct{}) {
		p := &pipe{in: make(chan []byte), out: make(chan []byte, 16)}
		p.done, p.close = context.WithCancel(context.Background())
		served := make(chan struct{})
		go func() { defer close(served); _ = s.ServeConn(context.Background(), p, proto.RoleWatch) }()
		t.Cleanup(func() { p.close(); <-served })
		return p, served
	}
	_, silent := serve()
	wrong, wrongServed := serve()
	(&client{t: t, send: func(b []byte) { wrong.in <- b }}).request("hello", proto.HelloParams{Major: proto.Major + 1})
	greeted, greetedServed := serve()
	(&client{t: t, send: func(b []byte) { greeted.in <- b }}).request("hello", proto.HelloParams{Major: proto.Major})
	for name, served := range map[string]chan struct{}{"silent": silent, "refused hello": wrongServed} {
		select {
		case <-served:
		case <-time.After(10 * time.Second):
			t.Errorf("the %s connection was kept", name)
		}
	}
	select {
	case <-greetedServed:
		t.Error("a connection that said hello was closed")
	case <-time.After(3 * helloWait):
	}
}

// A handler still running as its connection ends may open a stream: the
// connection must still end, though the stream waits for the client's bytes.
func TestAStreamOpenedAsTheConnectionEndsDoesNotKeepIt(t *testing.T) {
	s := New(Options{})
	started, opened := make(chan struct{}), make(chan error, 1)
	s.Handle("files.read", Func(func(ctx context.Context, c *Conn, _ proto.Empty) (proto.StreamResult, error) {
		close(started)
		<-ctx.Done()
		id, err := c.Stream(ctx, func(st *Stream) error {
			_, err := io.ReadAll(st)
			return err
		})
		opened <- err
		return proto.StreamResult{Stream: id}, err
	}))
	p := &pipe{in: make(chan []byte), out: make(chan []byte, 16)}
	p.done, p.close = context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { defer close(served); _ = s.ServeConn(context.Background(), p, proto.RoleOwner) }()
	c := &client{t: t, send: func(b []byte) { p.in <- b }}
	c.request("hello", proto.HelloParams{Major: proto.Major})
	c.request("files.read", proto.Empty{})
	<-started
	p.close()
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("the connection was kept by a stream opened as it ended")
	}
	if err := <-opened; err == nil {
		t.Error("a stream was opened on a connection that had ended")
	}
}
