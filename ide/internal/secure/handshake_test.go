package secure

// What each end refuses in the handshake.

import (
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
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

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
