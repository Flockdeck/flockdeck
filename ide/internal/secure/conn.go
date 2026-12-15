package secure

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/guard"
)

// Timing of sections 4.3 and 4.7. A zero field takes the specified value;
// anything else is for tests.
type Timing struct {
	Keepalive    time.Duration // sends one after 30 s of sending nothing
	Idle         time.Duration // closes after 90 s of receiving nothing
	MaxAge       time.Duration // host closes: 1 h
	MaxBytes     int64         // host closes: 1 GiB, both directions
	ReplaceAge   time.Duration // device replaces: 55 min
	ReplaceBytes int64         // device replaces: 900 MiB
}

func (t Timing) withDefaults() Timing {
	def := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	def(&t.Keepalive, 30*time.Second)
	def(&t.Idle, 90*time.Second)
	def(&t.MaxAge, time.Hour)
	def(&t.ReplaceAge, 55*time.Minute)
	if t.MaxBytes == 0 {
		t.MaxBytes = 1 << 30
	}
	if t.ReplaceBytes == 0 {
		t.ReplaceBytes = 900 << 20
	}
	return t
}

// idleConn closes the connection when a read has waited too long. Every end
// reads all the time, so this is the 90 seconds of section 4.3.
type idleConn struct {
	net.Conn
	mu   sync.Mutex
	idle time.Duration // 0 until the connection is accepted
}

func (c *idleConn) Read(b []byte) (int, error) {
	c.mu.Lock()
	idle := c.idle
	c.mu.Unlock()
	if idle > 0 {
		t := time.AfterFunc(idle, func() { c.Conn.Close() })
		defer t.Stop()
	}
	return c.Conn.Read(b)
}

func (c *idleConn) setIdle(d time.Duration) {
	c.mu.Lock()
	c.idle = d
	c.mu.Unlock()
}

// Conn is an accepted channel. On flockdeck/1 each message is one protocol
// frame, so it serves as an api.Transport; on flockdeck-pair/1 each is one
// JSON object and no frame is ever carried.
//
// Someone must be reading it all the time.
type Conn struct {
	raw   *idleConn
	tc    *tls.Conn
	alpn  string
	peer  PublicKeys
	limit int

	writeMu sync.Mutex // one record, one write

	mu       sync.Mutex
	bytes    int64
	maxBytes int64 // close at this many, 0 for never
	dueBytes int64 // ask for replacement at this many, 0 for never
	lastSent time.Time
	timers   []*time.Timer
	onClose  []func()
	closed   bool

	done    chan struct{}
	replace chan struct{}
	due     sync.Once
}

func newConn(raw *idleConn, tc *tls.Conn, peer PublicKeys, timing Timing) *Conn {
	c := &Conn{
		raw: raw, tc: tc, peer: peer,
		alpn:     tc.ConnectionState().NegotiatedProtocol,
		limit:    maxAPI,
		lastSent: time.Now(),
		done:     make(chan struct{}),
		replace:  make(chan struct{}),
	}
	if c.alpn == ALPNPair {
		c.limit = maxSetup
	}
	raw.setIdle(timing.Idle)
	go c.keepalive(timing.Keepalive)
	return c
}

// keepalive sends an empty record once nothing has gone out for a period.
func (c *Conn) keepalive(period time.Duration) {
	defer guard.Recover("keeping a connection alive")
	t := time.NewTimer(period)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
		}
		c.mu.Lock()
		wait := period - time.Since(c.lastSent)
		c.mu.Unlock()
		if wait <= 0 {
			if c.write() != nil {
				c.Close()
				return
			}
			wait = period
		}
		t.Reset(wait)
	}
}

// ALPN is which protocol the connection is.
func (c *Conn) ALPN() string { return c.alpn }

// Peer is the keys the other end proved it holds. On a device's pairing
// connection they match the link's fingerprint.
func (c *Conn) Peer() PublicKeys { return c.peer }

// Done is closed when the connection is.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Replace is closed when a device should open this connection's successor
// (section 4.7). It never fires on a host.
func (c *Conn) Replace() <-chan struct{} { return c.replace }

func (c *Conn) askReplace() { c.due.Do(func() { close(c.replace) }) }

func (c *Conn) count(n int) {
	c.mu.Lock()
	c.bytes += int64(n)
	over := c.maxBytes > 0 && c.bytes >= c.maxBytes
	due := c.dueBytes > 0 && c.bytes >= c.dueBytes
	c.mu.Unlock()
	if due {
		c.askReplace()
	}
	if over {
		c.Close()
	}
}

func (c *Conn) after(d time.Duration, f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.timers = append(c.timers, time.AfterFunc(d, f))
	}
}

// whenClosed runs f once the connection is closed, at once if it already is.
func (c *Conn) whenClosed(f func()) {
	c.mu.Lock()
	if !c.closed {
		c.onClose = append(c.onClose, f)
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	f()
}

// write sends msgs, a record each, in one write to the TLS connection, so
// that records sent together travel as one TLS record, and one relay
// message, where they fit. None sends a keepalive.
func (c *Conn) write(msgs ...[]byte) error {
	var rec []byte
	for _, msg := range msgs {
		r, err := encodeRecord(msg, c.limit)
		if err != nil {
			return err
		}
		rec = append(rec, r...)
	}
	if len(msgs) == 0 {
		rec, _ = encodeRecord(nil, c.limit)
	}
	c.writeMu.Lock()
	_, err := c.tc.Write(rec)
	c.writeMu.Unlock()
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.lastSent = time.Now()
	c.mu.Unlock()
	c.count(len(rec))
	return nil
}

// Write sends one message. An error, and the end of ctx, closes the
// connection.
func (c *Conn) Write(ctx context.Context, msg []byte) error {
	return c.WriteAll(ctx, [][]byte{msg})
}

// WriteAll sends msgs in order, together. An error, and the end of ctx,
// closes the connection.
func (c *Conn) WriteAll(ctx context.Context, msgs [][]byte) error {
	for _, msg := range msgs {
		if len(msg) == 0 {
			return errors.New("secure: an empty message is a keepalive")
		}
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := c.write(msgs...); err != nil {
		c.Close()
		return err
	}
	return nil
}

// Read returns the next message. Any error, and the end of ctx, closes the
// connection. Only one Read may run at a time.
func (c *Conn) Read(ctx context.Context) ([]byte, error) {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	for {
		msg, err := readRecord(c.tc, c.limit)
		if err != nil {
			c.Close()
			return nil, err
		}
		c.count(paddedSize(len(msg)))
		if len(msg) > 0 {
			return msg, nil
		}
	}
}

// Close ends the connection. It is safe to call more than once, and from a
// revoke while other goroutines are reading and writing.
func (c *Conn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	timers, onClose := c.timers, c.onClose
	c.timers, c.onClose = nil, nil
	c.mu.Unlock()
	close(c.done)
	for _, t := range timers {
		t.Stop()
	}
	// A peer that has stopped reading must not hold this up.
	force := time.AfterFunc(time.Second, func() { c.raw.Close() })
	err := c.tc.Close()
	force.Stop()
	for _, f := range onClose {
		f()
	}
	return err
}
