package secure

// The test harness: identities, a device list and a host and device joined
// over a loopback socket.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func newID(t testing.TB) *Identity {
	t.Helper()
	signer, err := NewSigner(NewSeed())
	if err != nil {
		t.Fatal(err)
	}
	id, err := NewIdentity(NewSeed(), signer)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type entry struct {
	ed       []byte
	verified bool
	role     proto.Role
}

// list is a device list that records everything that could change state.
type list struct {
	mu             sync.Mutex
	devices        map[string]entry
	admitted, live int
	known          int
	conns          []io.Closer
}

func (l *list) add(k PublicKeys, verified bool, role proto.Role) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.devices == nil {
		l.devices = map[string]entry{}
	}
	l.devices[string(k.MLDSA)] = entry{k.Ed25519, verified, role}
}

func (l *list) revoke(k PublicKeys) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.devices, string(k.MLDSA))
	for _, c := range l.conns {
		c.Close()
	}
}

func (l *list) Known(mk []byte) ([]byte, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.known++
	e, ok := l.devices[string(mk)]
	return e.ed, ok
}

func (l *list) Admit(peer PublicKeys, c io.Closer) (Admission, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.devices[string(peer.MLDSA)]
	if !ok || !bytes.Equal(e.ed, peer.Ed25519) {
		return Admission{}, errors.New("gone")
	}
	l.admitted++
	l.live++
	l.conns = append(l.conns, c)
	return Admission{Verified: e.verified, Role: e.role, Release: func() {
		l.mu.Lock()
		l.live--
		l.mu.Unlock()
	}}, nil
}

func (l *list) counts() (admitted, live int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.admitted, l.live
}

// pipe is two ends of a loopback connection.
func pipe(t testing.TB) (device, host net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		got <- c
	}()
	device, err = net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	host = <-got
	deadline := time.Now().Add(20 * time.Second)
	device.SetDeadline(deadline)
	host.SetDeadline(deadline)
	t.Cleanup(func() { device.Close(); host.Close() })
	return device, host
}

type accepted struct {
	conn *Conn
	role proto.Role
	err  error
}

func accept(h *Host, raw net.Conn) <-chan accepted {
	ch := make(chan accepted, 1)
	go func() {
		c, r, err := h.Accept(context.Background(), raw)
		ch <- accepted{c, r, err}
	}()
	return ch
}

type fixture struct {
	host, device *Identity
	list         *list
	h            *Host
}

func setup(t testing.TB) *fixture {
	f := &fixture{host: newID(t), device: newID(t), list: &list{}}
	f.list.add(f.device.Public(), true, proto.RoleOwner)
	f.h = &Host{Identity: f.host, Devices: f.list}
	return f
}

// connect runs a successful flockdeck/1 connection.
func (f *fixture) connect(t *testing.T, raw func(net.Conn) net.Conn, timing Timing) (device, host *Conn) {
	t.Helper()
	d, h := pipe(t)
	if raw != nil {
		d = raw(d)
	}
	ch := accept(f.h, h)
	dc, _, err := Dial(context.Background(), d, f.device, f.host.Public(), timing)
	a := <-ch
	if err != nil || a.err != nil {
		t.Fatal("dial:", err, "accept:", a.err)
	}
	t.Cleanup(func() { dc.Close(); a.conn.Close() })
	return dc, a.conn
}

func wantRefused(t *testing.T, a accepted, reason Reason) {
	t.Helper()
	var r *Refusal
	if a.conn != nil || !errors.As(a.err, &r) || r.Reason != reason {
		t.Errorf("accept: %v, want refusal %q", a.err, reason)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never:", what)
		}
	}
}

func closed(c *Conn) bool {
	select {
	case <-c.Done():
		return true
	default:
		return false
	}
}

func (r revokedLate) Admit(p PublicKeys, c io.Closer) (Admission, error) {
	r.revoke(p)
	return r.list.Admit(p, c)
}
