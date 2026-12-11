// These tests run natively and, with GOOS=js GOARCH=wasm, under node.
package secure

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fill(b byte, n int) []byte { return bytes.Repeat([]byte{b}, n) }

// The expected values were computed from the specification's formulae outside
// this program.
func TestVectors(t *testing.T) {
	host := PublicKeys{MLDSA: fill(1, 2592), Ed25519: fill(2, 32)}
	device := PublicKeys{MLDSA: fill(3, 2592), Ed25519: fill(4, 32)}
	hf, df := host.Fingerprint(), device.Fingerprint()
	if got, want := hex.EncodeToString(hf[:]), "35a87d66cd4595d2527bfe5da180c48163a9567b930a523d7ced30b95be3ca53cb488d2a6df2262c58829b666a4e039e"; got != want {
		t.Errorf("fingerprint %s", got)
	}
	code := SafetyCode(host, device)
	if got, want := strings.Join(code[:], " "), "18085 96502 70115 06478 46122 22459 73780 48122"; got != want {
		t.Errorf("safety code %s", got)
	}
	sum := func(b []byte) string { h := sha512.Sum384(b); return hex.EncodeToString(h[:]) }
	bind := bindingMessage("device", ALPN, fill(5, 32), []byte("host cert"), []byte("device cert"))
	if got, want := sum(bind), "d6506b1d7b65011304998050c6ab028d0e640feafa389309d13b3091dfdb033704e7b6796fb80ab4262fa4660c3a129f"; got != want {
		t.Errorf("binding message %s", got)
	}
	grant := Grant{Host: hf, Device: df, Method: "devices.setRole", Target: df[:], Role: "owner", Nonce: fill(6, 32)}
	if got, want := sum(grant.Message()), "5e4558ee7500c2535e126ef4ec19453169ffc614ba49f4f1b0d204e7b41e99be7863a40a9a9c58969525d52236819e94"; got != want {
		t.Errorf("grant message %s", got)
	}
}

func goodState(t *testing.T) tls.ConnectionState {
	t.Helper()
	signer, err := NewSigner(NewSeed())
	if err != nil {
		t.Fatal(err)
	}
	id, err := NewIdentity(NewSeed(), signer)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(id.der())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cert.PublicKey.(*mldsa.PublicKey); !ok {
		t.Fatalf("certificate key is %T", cert.PublicKey)
	}
	return tls.ConnectionState{Version: tls.VersionTLS13, CurveID: group,
		CipherSuite: tls.TLS_CHACHA20_POLY1305_SHA256, NegotiatedProtocol: ALPN,
		PeerCertificates: []*x509.Certificate{cert}}
}

func TestCheckState(t *testing.T) {
	good := goodState(t)
	if _, err := checkState(good, []string{ALPN}, allowedSuites); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		change func(*tls.ConnectionState)
		reason Reason
	}{
		"TLS 1.2":        {func(s *tls.ConnectionState) { s.Version = tls.VersionTLS12 }, ReasonVersion},
		"X25519MLKEM768": {func(s *tls.ConnectionState) { s.CurveID = tls.X25519MLKEM768 }, ReasonGroup},
		"P-384 alone":    {func(s *tls.ConnectionState) { s.CurveID = tls.CurveP384 }, ReasonGroup},
		"unknown suite":  {func(s *tls.ConnectionState) { s.CipherSuite = tls.TLS_RSA_WITH_AES_128_GCM_SHA256 }, ReasonSuite},
		"empty ALPN":     {func(s *tls.ConnectionState) { s.NegotiatedProtocol = "" }, ReasonALPN},
		"unasked ALPN":   {func(s *tls.ConnectionState) { s.NegotiatedProtocol = ALPNPair }, ReasonALPN},
		"no certificate": {func(s *tls.ConnectionState) { s.PeerCertificates = nil }, ReasonCert},
		"two certificates": {func(s *tls.ConnectionState) {
			s.PeerCertificates = []*x509.Certificate{s.PeerCertificates[0], s.PeerCertificates[0]}
		}, ReasonCert},
	} {
		state := good
		c.change(&state)
		_, err := checkState(state, []string{ALPN}, allowedSuites)
		var r *Refusal
		if !errors.As(err, &r) || r.Reason != c.reason {
			t.Errorf("%s: %v, want %s", name, err, c.reason)
		}
	}
}

// The WebAssembly build takes ChaCha20 only; a native one also takes AES.
func TestSuitesOfThisBuild(t *testing.T) {
	for _, suite := range []uint16{tls.TLS_AES_128_GCM_SHA256, tls.TLS_AES_256_GCM_SHA384} {
		state := goodState(t)
		state.CipherSuite = suite
		_, err := checkState(state, []string{ALPN}, allowedSuites)
		if wasm := runtime.GOARCH == "wasm"; wasm != (err != nil) {
			t.Errorf("%s on %s: %v", tls.CipherSuiteName(suite), runtime.GOARCH, err)
		}
	}
}

func TestRecords(t *testing.T) {
	for _, n := range []int{0, 1, 1019, 1020, 1021, 2044, 4096, 70000, maxAPI} {
		content := fill(7, n)
		rec, err := encodeRecord(content, maxAPI)
		if err != nil {
			t.Fatal(n, err)
		}
		if len(rec)%1024 != 0 || len(rec) < n+4 || len(rec) >= n+4+1024 {
			t.Errorf("%d bytes became a record of %d", n, len(rec))
		}
		got, err := readRecord(bytes.NewReader(rec), maxAPI)
		if err != nil || !bytes.Equal(got, content) {
			t.Errorf("%d: %v", n, err)
		}
	}
	if _, err := encodeRecord(make([]byte, maxSetup+1), maxSetup); !errors.Is(err, ErrRecord) {
		t.Error("wrote a record over the limit:", err)
	}
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += n
	return n, err
}

func TestRecordRefusals(t *testing.T) {
	good, _ := encodeRecord([]byte("hello"), maxSetup)

	over := &countingReader{r: bytes.NewReader(append([]byte{0xff, 0xff, 0xff, 0xff}, good...))}
	if _, err := readRecord(over, maxAPI); !errors.Is(err, ErrRecord) || over.n != 4 {
		t.Errorf("over the limit: %v after %d bytes", err, over.n)
	}
	dirty := bytes.Clone(good)
	dirty[len(dirty)-1] = 1
	if _, err := readRecord(bytes.NewReader(dirty), maxSetup); !errors.Is(err, ErrRecord) {
		t.Error("non-zero padding:", err)
	}
	for _, n := range []int{2, 4, 7, len(good) - 1} {
		if _, err := readRecord(bytes.NewReader(good[:n]), maxSetup); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("cut at %d: %v", n, err)
		}
	}
}

func TestBackoff(t *testing.T) {
	var b Backoff
	within := func(step time.Duration) {
		t.Helper()
		if d := b.Delay(); d < step/2 || d > step {
			t.Errorf("delay %v, want within the step %v", d, step)
		}
	}
	step := time.Second
	for range 12 {
		within(step)
		step = min(step*3/2, time.Minute)
	}
	if step != time.Minute {
		t.Fatalf("the step reached %v, want a minute", step)
	}
	within(time.Minute)
	b.Ended(59 * time.Second)
	within(time.Minute)
	b.Ended(time.Minute)
	within(time.Second)
	within(1500 * time.Millisecond)
}

// The first retry after a relay restart is spread over half a second, so
// the devices and hosts it cut off do not all come back at the same moment.
// Before, every one waited exactly a second.
func TestBackoffSpreadsTheFirstRetry(t *testing.T) {
	seen := map[time.Duration]bool{}
	for range 100 {
		var b Backoff
		seen[b.Delay()] = true
	}
	if len(seen) < 50 {
		t.Errorf("100 first delays took %d values, want them spread", len(seen))
	}
}

// A restarting relay is tried every second or two for about a minute, once
// per outage; then the delay doubles from where it was.
func TestBackoffAfterARestart(t *testing.T) {
	var b Backoff
	b.Delay()
	b.Delay()
	step := b.next // where the growing delays had got to
	b.Restarting()
	var quick time.Duration
	for range restartTries {
		d := b.Delay()
		if d < restartStep/2 || d > restartStep*3/2 {
			t.Fatalf("a quick try after %v, want %v to %v", d, restartStep/2, restartStep*3/2)
		}
		quick += d
		b.Restarting() // each refusal says it again
	}
	if quick < 30*time.Second || quick > 90*time.Second {
		t.Errorf("the quick tries took %v, want about a minute", quick)
	}
	if d := b.Delay(); d < step/2 || d > step {
		t.Errorf("after the quick tries the delay is %v, want the step they left off at, %v, spread", d, step)
	}
	// A relay that takes the connection and soon closes it as going away
	// again is not given quick tries again.
	b.Ended(time.Second)
	b.Restarting()
	if grown := b.next; b.Delay() < grown/2 {
		t.Errorf("a relay closing soon after a restart was given quick tries again")
	}
	// One that stayed up is: the next restart is a new outage.
	b.Ended(time.Minute)
	b.Restarting()
	if d := b.Delay(); d > restartStep*3/2 {
		t.Errorf("a second restart waited %v", d)
	}
}

// The numbers come from ide/docs/channel.md, 4.3 and 4.6.
func TestTimingDefaults(t *testing.T) {
	got := Timing{}.withDefaults()
	want := Timing{Keepalive: 30 * time.Second, Idle: 90 * time.Second, MaxAge: time.Hour, MaxBytes: 1 << 30,
		ReplaceAge: 55 * time.Minute, ReplaceBytes: 900 << 20}
	if got != want {
		t.Errorf("%+v", got)
	}
}
