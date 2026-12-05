//go:build !js

package secure

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

var _ api.Transport = (*Conn)(nil)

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

func (r revokedLate) Admit(p PublicKeys, c io.Closer) (Admission, error) {
	r.revoke(p)
	return r.list.Admit(p, c)
}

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

// rawDial finishes TLS as a device would and stops before the binding.
func (f *fixture) rawDial(t *testing.T, alpn string, change func(*tls.Config)) (*session, <-chan accepted) {
	t.Helper()
	d, h := pipe(t)
	ch := accept(f.h, h)
	cfg := clientConfig(f.device, alpn, nil)
	if change != nil {
		change(cfg)
	}
	tc := tls.Client(d, cfg)
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	s, err := newSession(tc, f.device, false)
	if err != nil {
		t.Fatal(err)
	}
	return s, ch
}

func TestBadBinding(t *testing.T) {
	f := setup(t)
	signer := f.device.signer
	sign := func(s *session, role string) string {
		sig, err := signer.SignBinding(s.message(role))
		if err != nil {
			t.Fatal(err)
		}
		return b64.EncodeToString(sig)
	}
	var elsewhere string
	first, ch := f.rawDial(t, ALPN, nil)
	elsewhere = sign(first, signerDevice)
	first.tc.Close()
	<-ch

	key := b64.EncodeToString(signer.Public())
	otherKey, _ := NewSigner(NewSeed())
	for name, msg := range map[string]func(*session) any{
		"missing":           func(*session) any { return struct{}{} },
		"empty":             func(*session) any { return bindingMsg{} },
		"not base64url":     func(*session) any { return bindingMsg{Sig: "!!"} },
		"wrong":             func(*session) any { return bindingMsg{Sig: b64.EncodeToString(make([]byte, 64))} },
		"for the host role": func(s *session) any { return bindingMsg{Sig: sign(s, signerHost)} },
		"replayed":          func(*session) any { return bindingMsg{Sig: elsewhere} },
		"carries a key":     func(s *session) any { return bindingMsg{Sig: sign(s, signerDevice), Ed25519: &key} },
		"another key": func(s *session) any {
			sig, _ := otherKey.SignBinding(s.message(signerDevice))
			return bindingMsg{Sig: b64.EncodeToString(sig)}
		},
		"unknown field": func(s *session) any {
			return map[string]string{"sig": sign(s, signerDevice), "x": "y"}
		},
		"an API frame": func(*session) any { return nil },
	} {
		s, ch := f.rawDial(t, ALPN, nil)
		if v := msg(s); v != nil {
			if err := writeJSON(s.tc, v); err != nil {
				t.Fatal(err)
			}
		} else {
			frame, _ := proto.Frame{Type: proto.FrameControl, Payload: []byte(`{"id":1,"method":"hello"}`)}.Encode()
			rec, _ := encodeRecord(frame, maxAPI)
			s.tc.Write(rec)
		}
		t.Run(name, func(t *testing.T) {
			wantRefused(t, <-ch, ReasonBinding)
			if _, err := readRecord(s.tc, maxSetup); err == nil {
				t.Error("the host answered")
			}
		})
	}
	if n, _ := f.list.counts(); n != 0 {
		t.Error("a bad binding was admitted")
	}
}

// stolen is a paired certificate presented by someone without its private key.
func stolen(t *testing.T, victim *Identity) tls.Certificate {
	key, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: victim.cert.Certificate, PrivateKey: key}
}

func TestCertificateWithoutItsKey(t *testing.T) {
	f := setup(t)
	d, h := pipe(t)
	ch := accept(f.h, h)
	cfg := clientConfig(f.device, ALPN, nil)
	cfg.Certificates = []tls.Certificate{stolen(t, f.device)}
	tc := tls.Client(d, cfg)
	if err := tc.Handshake(); err == nil {
		io.ReadAll(tc)
	}
	wantRefused(t, <-ch, ReasonHandshake)
	if n, live := f.list.counts(); n != 0 || live != 0 {
		t.Error("lastSeen or the live set changed")
	}

	d, h = pipe(t)
	server := serverConfig(f.host, []string{ALPN}, nil)
	server.Certificates = []tls.Certificate{stolen(t, f.host)}
	go func() {
		s := tls.Server(h, server)
		s.Handshake()
		io.Copy(io.Discard, s)
		h.Close()
	}()
	c, _, err := Dial(context.Background(), d, f.device, f.host.Public(), Timing{})
	if c != nil || err == nil {
		t.Error("accepted a host without its key")
	}
}

func selfSigned(t *testing.T, key crypto.Signer) tls.Certificate {
	template := &x509.Certificate{SerialNumber: big.NewInt(1),
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestHostRefusesHandshakes(t *testing.T) {
	_, edKey, _ := ed25519.GenerateKey(nil)
	ecKey, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	small, _ := mldsa.GenerateKey(mldsa.MLDSA65())
	for name, c := range map[string]struct {
		change func(*tls.Config)
		reason Reason
	}{
		"TLS 1.2":               {func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12 }, ReasonHandshake},
		"another group":         {func(c *tls.Config) { c.CurvePreferences = []tls.CurveID{tls.X25519MLKEM768} }, ReasonHandshake},
		"no ALPN":               {func(c *tls.Config) { c.NextProtos = nil }, ReasonALPN},
		"unknown ALPN":          {func(c *tls.Config) { c.NextProtos = []string{"flockdeck/2"} }, ReasonHandshake},
		"no client certificate": {func(c *tls.Config) { c.Certificates = nil }, ReasonHandshake},
		"Ed25519 certificate":   {func(c *tls.Config) { c.Certificates = []tls.Certificate{selfSigned(t, edKey)} }, ReasonCert},
		"ECDSA certificate":     {func(c *tls.Config) { c.Certificates = []tls.Certificate{selfSigned(t, ecKey)} }, ReasonCert},
		"ML-DSA-65 certificate": {func(c *tls.Config) { c.Certificates = []tls.Certificate{selfSigned(t, small)} }, ReasonCert},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			d, h := pipe(t)
			ch := accept(f.h, h)
			cfg := clientConfig(f.device, ALPN, nil)
			c.change(cfg)
			go func() {
				tc := tls.Client(d, cfg)
				tc.Handshake()
				io.Copy(io.Discard, tc)
			}()
			wantRefused(t, <-ch, c.reason)
			if f.list.known != 0 {
				t.Error("the list was asked")
			}
		})
	}
}

func TestDeviceRefusesHandshakes(t *testing.T) {
	f := setup(t)
	for name, c := range map[string]struct {
		change func(*tls.Config)
		want   error
	}{
		"TLS 1.2":       {func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12 }, ErrRefused},
		"another group": {func(c *tls.Config) { c.CurvePreferences = []tls.CurveID{tls.X25519MLKEM768} }, ErrRefused},
		"unknown ALPN":  {func(c *tls.Config) { c.NextProtos = []string{"flockdeck/2"} }, ErrVersion},
		"empty ALPN":    {func(c *tls.Config) { c.NextProtos = nil }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			d, h := pipe(t)
			cfg := serverConfig(f.host, []string{ALPN}, nil)
			c.change(cfg)
			go func() {
				tc := tls.Server(h, cfg)
				tc.Handshake()
				io.Copy(io.Discard, tc)
				h.Close()
			}()
			conn, _, err := Dial(context.Background(), d, f.device, f.host.Public(), Timing{})
			var r *Refusal
			switch {
			case conn != nil || err == nil:
				t.Fatal("accepted")
			case c.want == nil && (!errors.As(err, &r) || r.Reason != ReasonALPN):
				t.Error(err)
			case c.want != nil && !errors.Is(err, c.want):
				t.Error(err)
			}
		})
	}
}

// fakeHost does the host's side up to the point step takes over.
func (f *fixture) fakeHost(t *testing.T, step func(*session)) net.Conn {
	d, h := pipe(t)
	go func() {
		tc := tls.Server(h, serverConfig(f.host, []string{ALPN, ALPNPair}, nil))
		if tc.Handshake() != nil {
			return
		}
		s, err := newSession(tc, f.host, true)
		if err != nil {
			return
		}
		var m bindingMsg
		if readJSON(tc, &m) != nil {
			return
		}
		step(s)
		io.Copy(io.Discard, tc)
		h.Close()
	}()
	return d
}

func TestDeviceWaitsForBindingAndStatus(t *testing.T) {
	f := setup(t)
	frame := func(s *session) {
		rec, _ := encodeRecord([]byte{1, 0, 0, 0, 0, '{', '}'}, maxAPI)
		s.tc.Write(rec)
	}
	for name, c := range map[string]struct {
		step func(*session)
		want error
	}{
		"frame for a binding": {frame, ErrHostKey},
		"wrong role": {func(s *session) {
			sig, _ := f.host.signer.SignBinding(s.message(signerDevice))
			writeJSON(s.tc, bindingMsg{Sig: b64.EncodeToString(sig)})
		}, ErrHostKey},
		"frame before ready": {func(s *session) { s.send(signerHost, f.host.signer); frame(s) }, ErrRecord},
		"unknown status": {func(s *session) {
			s.send(signerHost, f.host.signer)
			writeJSON(s.tc, statusMsg{Status: "ready", Role: "root"})
		}, ErrRecord},
		"closed": {func(s *session) { s.tc.Close() }, ErrRefused},
	} {
		d := f.fakeHost(t, c.step)
		conn, _, err := Dial(context.Background(), d, f.device, f.host.Public(), Timing{})
		if conn != nil || !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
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
	time.Sleep(time.Second)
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

func (f *fixture) openLink(d time.Duration) {
	expires := time.Now().Add(d)
	f.h.Pairing = func() (time.Time, bool) { return expires, true }
}

func (f *fixture) pair(t *testing.T) (*Conn, accepted, error) {
	d, h := pipe(t)
	ch := accept(f.h, h)
	c, err := DialPair(context.Background(), d, f.device, f.host.Fingerprint(), Timing{})
	return c, <-ch, err
}

func TestPairing(t *testing.T) {
	f := setup(t)
	f.device = newID(t) // not in the list
	f.openLink(time.Minute)
	dc, a, err := f.pair(t)
	if err != nil || a.err != nil {
		t.Fatal(err, a.err)
	}
	if !a.conn.Peer().Equal(f.device.Public()) || !dc.Peer().Equal(f.host.Public()) || a.conn.ALPN() != ALPNPair || a.role != "" {
		t.Fatal("wrong peers, protocol or role")
	}
	if f.list.known != 0 || f.list.admitted != 0 {
		t.Error("pairing touched the list")
	}
	ctx := context.Background()
	if err := dc.Write(ctx, []byte(`{"pair":{}}`)); err != nil {
		t.Fatal(err)
	}
	if got, err := a.conn.Read(ctx); err != nil || string(got) != `{"pair":{}}` {
		t.Fatal(string(got), err)
	}
	if err := dc.Write(ctx, make([]byte, maxSetup+1)); err == nil {
		t.Error("an API-sized message on a pairing connection")
	}
}

func TestPairingFingerprintMismatch(t *testing.T) {
	f := setup(t)
	f.openLink(time.Minute)
	d, h := pipe(t)
	ch := accept(f.h, h)
	c, err := DialPair(context.Background(), d, f.device, newID(t).Fingerprint(), Timing{})
	a := <-ch
	if c != nil || !errors.Is(err, ErrHostKey) {
		t.Fatal(err)
	}
	if a.conn != nil {
		if got, err := a.conn.Read(context.Background()); err == nil {
			t.Fatalf("the device sent %q", got)
		}
	}
}

func TestPairingNeedsAnOpenLink(t *testing.T) {
	f := setup(t)
	c, a, err := f.pair(t)
	if c != nil || a.conn != nil || !errors.Is(err, ErrVersion) {
		t.Error("with no link:", err, a.err)
	}
	f.openLink(-time.Second)
	if c, a, _ := f.pair(t); c != nil || a.conn != nil {
		t.Error("with an expired link")
	}
}

func TestPairingLimits(t *testing.T) {
	f := setup(t)
	f.openLink(time.Minute)
	var first *Conn
	for i := range 2 {
		_, a, err := f.pair(t)
		if err != nil || a.err != nil {
			t.Fatal(err, a.err)
		}
		if i == 0 {
			first = a.conn
		}
	}
	_, a, err := f.pair(t)
	wantRefused(t, a, ReasonBusy)
	if err == nil {
		t.Error("a third pairing connection")
	}
	first.Close()
	if _, a, err := f.pair(t); err != nil || a.err != nil {
		t.Error("the place was not given back:", err, a.err)
	}

	f = setup(t)
	f.openLink(500 * time.Millisecond)
	_, a, err = f.pair(t)
	if err != nil || a.err != nil {
		t.Fatal(err, a.err)
	}
	eventually(t, "closed at the link's expiry", func() bool { return closed(a.conn) })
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
