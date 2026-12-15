//go:build !js

package secure

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

var _ api.Transport = (*Conn)(nil)

func TestReadyAndFrames(t *testing.T) {
	for _, role := range []proto.Role{proto.RoleOwner, proto.RoleWatch} {
		f := setup(t)
		f.list.add(f.device.Public(), true, role)
		d, h := pipe(t)
		ch := accept(f.h, h)
		dc, got, err := Dial(context.Background(), d, f.device, f.host.Public(), Timing{})
		a := <-ch
		if err != nil || a.err != nil || got != role || a.role != role {
			t.Fatal(err, a.err, got, a.role)
		}
		if !a.conn.Peer().Equal(f.device.Public()) || a.conn.ALPN() != ALPN {
			t.Fatal("wrong peer or protocol")
		}
		cs := dc.tc.ConnectionState()
		if cs.Version != tls.VersionTLS13 || cs.CurveID != tls.SecP384r1MLKEM1024 || cs.DidResume {
			t.Fatalf("version %x group %v resumed %v", cs.Version, cs.CurveID, cs.DidResume)
		}
		ctx := context.Background()
		big := bytes.Repeat([]byte{9}, maxAPI)
		for _, msg := range [][]byte{[]byte("up"), big} {
			errc := make(chan error, 1)
			go func() { errc <- dc.Write(ctx, msg) }()
			back, err := a.conn.Read(ctx)
			if err != nil || !bytes.Equal(back, msg) || <-errc != nil {
				t.Fatal("to host:", len(back), err)
			}
			go func() { errc <- a.conn.Write(ctx, msg) }()
			back, err = dc.Read(ctx)
			if err != nil || !bytes.Equal(back, msg) || <-errc != nil {
				t.Fatal("to device:", len(back), err)
			}
		}
		dc.Close()
		if _, err := a.conn.Read(ctx); err == nil {
			t.Fatal("read after the peer closed")
		}
		eventually(t, "released", func() bool { _, live := f.list.counts(); return live == 0 })
	}
}

func TestPendingDeviceIsToldAndClosed(t *testing.T) {
	f := setup(t)
	f.list.add(f.device.Public(), false, "")
	d, h := pipe(t)
	ch := accept(f.h, h)
	c, _, err := Dial(context.Background(), d, f.device, f.host.Public(), Timing{})
	a := <-ch
	if c != nil || a.conn != nil || !errors.Is(err, ErrPending) || !errors.Is(a.err, ErrPending) {
		t.Fatal(err, a.err)
	}
	if _, live := f.list.counts(); live != 0 {
		t.Error("left in the live set")
	}
}

func TestUnknownAndRevokedKeys(t *testing.T) {
	for _, name := range []string{"unknown", "revoked"} {
		f := setup(t)
		device := f.device
		if name == "unknown" {
			device = newID(t)
		} else {
			f.list.revoke(device.Public())
		}
		d, h := pipe(t)
		ch := accept(f.h, h)
		_, _, err := Dial(context.Background(), d, device, f.host.Public(), Timing{})
		a := <-ch
		wantRefused(t, a, ReasonUnknown)
		var r *Refusal
		if errors.As(a.err, &r) && !bytes.Equal(r.Claimed, device.Public().MLDSA) {
			t.Error(name, "the refusal does not name the claimed key")
		}
		if !errors.Is(err, ErrRefused) {
			t.Error(name, "device saw", err)
		}
		if n, _ := f.list.counts(); n != 0 {
			t.Error(name, "was admitted")
		}
	}
}

// revokedLate is a list whose entry goes between the handshake and admission.
type revokedLate struct{ *list }

func TestRevokeBeforeAdmission(t *testing.T) {
	f := setup(t)
	f.h.Devices = revokedLate{f.list}
	d, h := pipe(t)
	ch := accept(f.h, h)
	_, _, err := Dial(context.Background(), d, f.device, f.host.Public(), Timing{})
	wantRefused(t, <-ch, ReasonDevices)
	if !errors.Is(err, ErrRefused) {
		t.Error(err)
	}
}

func TestRevokeDropsALiveConnection(t *testing.T) {
	f := setup(t)
	dc, hc := f.connect(t, nil, Timing{})
	f.list.revoke(f.device.Public())
	if _, err := hc.Read(context.Background()); err == nil {
		t.Error("the host still reads")
	}
	if _, err := dc.Read(context.Background()); err == nil {
		t.Error("the device still reads")
	}
	eventually(t, "released", func() bool { _, live := f.list.counts(); return live == 0 })
}

func TestChangedHostKey(t *testing.T) {
	f := setup(t)
	other := newID(t).Public()
	for name, pin := range map[string]PublicKeys{
		"ML-DSA":  {MLDSA: other.MLDSA, Ed25519: f.host.Public().Ed25519},
		"Ed25519": {MLDSA: f.host.Public().MLDSA, Ed25519: other.Ed25519},
	} {
		d, h := pipe(t)
		ch := accept(f.h, h)
		before := f.list.known
		c, _, err := Dial(context.Background(), d, f.device, pin, Timing{})
		a := <-ch
		if c != nil || !errors.Is(err, ErrHostKey) {
			t.Error(name, err)
		}
		// A wrong certificate stops the device before it sends its own.
		if name == "ML-DSA" && (f.list.known != before || a.err == nil) {
			t.Error("the wrong host learned the device")
		}
		if a.conn != nil {
			a.conn.Close()
		}
	}
}

// tamper changes what the device sends once armed.
type tamper struct {
	net.Conn
	mu sync.Mutex
	do func(b []byte, send func([]byte) (int, error)) (int, error)
}

func (c *tamper) Write(b []byte) (int, error) {
	c.mu.Lock()
	do := c.do
	c.do = nil
	c.mu.Unlock()
	if do != nil {
		return do(b, c.Conn.Write)
	}
	return c.Conn.Write(b)
}

func TestTamperedStream(t *testing.T) {
	ctx := context.Background()
	for name, do := range map[string]func([]byte, func([]byte) (int, error)) (int, error){
		"flipped byte": func(b []byte, send func([]byte) (int, error)) (int, error) {
			bad := bytes.Clone(b)
			bad[len(bad)/2] ^= 1
			return send(bad)
		},
		"replayed record": func(b []byte, send func([]byte) (int, error)) (int, error) {
			send(b)
			return send(b)
		},
		"truncated": func(b []byte, send func([]byte) (int, error)) (int, error) {
			send(b[:len(b)/2])
			return 0, errors.New("cut")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			var tm *tamper
			dc, hc := f.connect(t, func(c net.Conn) net.Conn { tm = &tamper{Conn: c}; return tm }, Timing{})
			tm.mu.Lock()
			tm.do = do
			tm.mu.Unlock()
			if err := dc.Write(ctx, []byte("message")); err != nil {
				dc.raw.Close()
			}
			if name == "replayed record" {
				if got, err := hc.Read(ctx); err != nil || string(got) != "message" {
					t.Fatal(string(got), err)
				}
			}
			if got, err := hc.Read(ctx); err == nil {
				t.Fatalf("read %q", got)
			}
			if !closed(hc) {
				t.Error("still open")
			}
		})
	}
}

func TestBadRecordsCloseTheConnection(t *testing.T) {
	good, _ := encodeRecord([]byte("x"), maxAPI)
	dirty := bytes.Clone(good)
	dirty[1000] = 1
	for name, b := range map[string][]byte{"over the limit": {0, 0x10, 0, 6}, "padding": dirty} {
		f := setup(t)
		dc, hc := f.connect(t, nil, Timing{})
		if _, err := dc.tc.Write(b); err != nil {
			t.Fatal(err)
		}
		if _, err := hc.Read(context.Background()); !errors.Is(err, ErrRecord) || !closed(hc) {
			t.Error(name, err)
		}
	}
}

func drain(c *Conn) {
	go func() {
		for {
			if _, err := c.Read(context.Background()); err != nil {
				return
			}
		}
	}()
}

func TestKeepaliveAndIdle(t *testing.T) {
	timing := Timing{Keepalive: 50 * time.Millisecond, Idle: 400 * time.Millisecond}
	f := setup(t)
	f.h.Timing = timing
	dc, hc := f.connect(t, nil, timing)
	drain(dc)
	drain(hc)
	// Past Idle, by when a channel nothing kept alive would have closed.
	time.Sleep(timing.Idle + 100*time.Millisecond)
	if closed(dc) || closed(hc) {
		t.Fatal("keepalives did not hold it open")
	}

	// A device that sends nothing is dropped.
	f = setup(t)
	f.h.Timing = Timing{Idle: 200 * time.Millisecond}
	_, hc = f.connect(t, nil, Timing{Keepalive: time.Hour})
	start := time.Now()
	if _, err := hc.Read(context.Background()); err == nil || time.Since(start) > 5*time.Second {
		t.Fatal("not closed for silence:", err)
	}
}

func replaceAsked(c *Conn) bool {
	select {
	case <-c.Replace():
		return true
	default:
		return false
	}
}

func TestLifetime(t *testing.T) {
	ctx := context.Background()

	f := setup(t)
	f.h.Timing = Timing{MaxAge: 100 * time.Millisecond}
	dc, hc := f.connect(t, nil, Timing{})
	eventually(t, "host closes at its age", func() bool { return closed(hc) })
	if _, err := dc.Read(ctx); err == nil {
		t.Error("device still reads")
	}

	f = setup(t)
	f.h.Timing = Timing{MaxBytes: 4096}
	dc, hc = f.connect(t, nil, Timing{})
	// Both directions are added: two records each way.
	for range 2 {
		if closed(hc) {
			t.Fatal("closed early")
		}
		if err := dc.Write(ctx, []byte("a")); err != nil {
			t.Fatal(err)
		}
		if _, err := hc.Read(ctx); err != nil {
			t.Fatal(err)
		}
		if closed(hc) {
			break
		}
		hc.Write(ctx, []byte("b"))
	}
	eventually(t, "host closes at its bytes", func() bool { return closed(hc) })

	f = setup(t)
	dc, _ = f.connect(t, nil, Timing{ReplaceAge: 100 * time.Millisecond})
	eventually(t, "replace by age", func() bool { return replaceAsked(dc) })
	if closed(dc) {
		t.Error("the old connection must stay until its replacement is ready")
	}

	dc, hc = f.connect(t, nil, Timing{ReplaceBytes: 2048})
	drain(hc)
	dc.Write(ctx, []byte("a"))
	if replaceAsked(dc) {
		t.Error("asked early")
	}
	dc.Write(ctx, []byte("a"))
	if !replaceAsked(dc) || closed(dc) {
		t.Error("no replacement asked at the byte limit")
	}
}

func TestWaitingLimits(t *testing.T) {
	f := setup(t)
	f.h.BindTimeout = time.Second
	var silent []<-chan accepted
	for range maxWaiting {
		_, h := pipe(t)
		silent = append(silent, accept(f.h, h))
	}
	eventually(t, "all waiting", func() bool { f.h.init(); return len(f.h.waiting) == maxWaiting })
	d, h := pipe(t)
	wantRefused(t, <-accept(f.h, h), ReasonBusy)
	d.Close()
	for _, ch := range silent {
		wantRefused(t, <-ch, ReasonTimeout)
	}
	if len(f.h.waiting) != 0 {
		t.Error("places not given back")
	}
	f.connect(t, nil, Timing{})
	if len(f.h.waiting) != 0 {
		t.Error("a ready connection holds a place")
	}

	// A device that finishes TLS and then stalls is also cut off.
	_, ch := f.rawDial(t, ALPN, nil)
	wantRefused(t, <-ch, ReasonTimeout)
}

func TestHostIdentityOnDisk(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadHostIdentity(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	first, err := EnsureHostIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := EnsureHostIdentity(dir)
	if err != nil || !again.Public().Equal(first.Public()) {
		t.Fatal("not the same identity:", err)
	}
	file := filepath.Join(dir, identityDir, mldsaFile)
	for name, damage := range map[string]func(){
		"damaged": func() { os.WriteFile(file, []byte("short"), 0o600) },
		"missing": func() { os.Remove(file) },
	} {
		damage()
		before, _ := os.ReadFile(filepath.Join(dir, identityDir, edFile))
		_, err := EnsureHostIdentity(dir)
		after, _ := os.ReadFile(filepath.Join(dir, identityDir, edFile))
		if err == nil || errors.Is(err, fs.ErrNotExist) || !bytes.Equal(before, after) {
			t.Error(name, "keys must stop remote access and stay:", err)
		}
		if b, _ := os.ReadFile(file); len(b) == SeedSize {
			t.Error(name, "was replaced")
		}
	}
}

// countedConn counts the writes made to a connection.
type countedConn struct {
	net.Conn
	writes atomic.Int32
}

func (c *countedConn) Write(b []byte) (int, error) {
	c.writes.Add(1)
	return c.Conn.Write(b)
}

// Messages written together share writes under TLS, a TLS record each 16 KiB,
// which over a tunnel is one relay message each, and arrive in order.
func TestMessagesWrittenTogetherShareWrites(t *testing.T) {
	f := setup(t)
	f.list.add(f.device.Public(), true, proto.RoleOwner)
	d, h := pipe(t)
	counted := &countedConn{Conn: h}
	ch := accept(f.h, counted)
	dc, _, err := Dial(context.Background(), d, f.device, f.host.Public(), Timing{})
	a := <-ch
	if err != nil || a.err != nil {
		t.Fatal(err, a.err)
	}
	defer dc.Close()
	msgs := make([][]byte, 20)
	for i := range msgs {
		msgs[i] = []byte(fmt.Sprintf(`{"event":"session.changed","n":%d}`, i))
	}
	before := counted.writes.Load()
	ctx := context.Background()
	if err := a.conn.WriteAll(ctx, msgs); err != nil {
		t.Fatal(err)
	}
	for i, want := range msgs {
		got, err := dc.Read(ctx)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("message %d: %q %v", i, got, err)
		}
	}
	if n := counted.writes.Load() - before; n != 2 {
		t.Errorf("20 messages took %d writes, want 2: 20 KiB of padded records is two TLS records", n)
	}
}
