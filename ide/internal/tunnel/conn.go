package tunnel

import (
	"context"
	"net"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

// maxMessage is the largest tunnel message the relay takes (section 8.5).
const maxMessage = 64 << 10

// streamConn is a tunnel socket as one byte stream.
//
// Close is what a revoke calls, under its lock, so it must not wait: it stops
// all further traffic, calls dropped and closes the socket behind the caller.
type streamConn struct {
	net.Conn
	ws      *websocket.Conn
	closed  atomic.Bool
	once    sync.Once
	dropped func()
}

func newStreamConn(ws *websocket.Conn, dropped func()) *streamConn {
	return &streamConn{Conn: websocket.NetConn(context.Background(), ws, websocket.MessageBinary), ws: ws, dropped: dropped}
}

func (c *streamConn) Read(b []byte) (int, error) {
	if c.closed.Load() {
		return 0, net.ErrClosed
	}
	return c.Conn.Read(b)
}

func (c *streamConn) Write(b []byte) (n int, err error) {
	for len(b) > 0 {
		if c.closed.Load() {
			return n, net.ErrClosed
		}
		m, err := c.Conn.Write(b[:min(len(b), maxMessage)])
		n += m
		if err != nil {
			return n, err
		}
		b = b[m:]
	}
	return n, nil
}

func (c *streamConn) Close() error {
	c.once.Do(func() {
		c.closed.Store(true)
		c.dropped()
		go c.ws.CloseNow()
	})
	return nil
}
