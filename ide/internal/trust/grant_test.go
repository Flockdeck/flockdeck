package trust

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

const testOrigin = "https://app.example"

// memConn is an API connection held in memory.
type memConn struct {
	in, out chan []byte
	closed  chan struct{}
	id      uint64
}

func (m *memConn) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-m.in:
		return b, nil
	case <-m.closed:
	case <-ctx.Done():
	}
	return nil, io.EOF
}

func (m *memConn) Write(_ context.Context, b []byte) error {
	select {
	case m.out <- b:
		return nil
	case <-m.closed:
		return io.EOF
	}
}

func (m *memConn) Close() error { return nil }

func (m *memConn) call(t *testing.T, method string, params, result any) *proto.Error {
	t.Helper()
	m.id++
	raw, _ := json.Marshal(params)
	body, _ := json.Marshal(proto.Request{ID: m.id, Method: method, Params: raw})
	frame, err := proto.Frame{Type: proto.FrameControl, Payload: body}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	m.in <- frame
	for {
		select {
		case b := <-m.out:
			f, err := proto.Decode(b)
			if err != nil {
				t.Fatal(err)
			}
			var r struct {
				ID     uint64          `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *proto.Error    `json:"error"`
			}
			if json.Unmarshal(f.Payload, &r) != nil || r.ID != m.id {
				continue
			}
			if r.Error == nil && result != nil {
				if err := json.Unmarshal(r.Result, result); err != nil {
					t.Fatal(err)
				}
			}
			return r.Error
		case <-time.After(5 * time.Second):
			t.Fatal("no answer to " + method)
		}
	}
}

// granter is a device with the keys and passkey it needs to grant.
type granter struct {
	id        string
	seed      []byte
	ed        ed25519.PrivateKey
	passkey   crypto.Signer // *ecdsa.PrivateKey (ES256) or *rsa.PrivateKey (RS256)
	identity  *secure.Identity
	conn      *memConn
	handshake secure.PublicKeys
}

type grants struct {
	*fixture
	srv *api.Server
}

func grantSetup(t *testing.T) *grants {
	f := setup(t)
	srv := api.New(api.Options{Machine: "build-01"})
	host := func() secure.PublicKeys { return f.id.Public() }
	Register(srv, f.s, host)
	RegisterGrants(srv, f.s, GrantOptions{Host: host, Origin: func() string { return testOrigin }})
	return &grants{f, srv}
}

func (g *grants) connect(ctx context.Context) *memConn {
	g.t.Helper()
	m := &memConn{in: make(chan []byte), out: make(chan []byte, 64), closed: make(chan struct{})}
	go g.srv.ServeConn(ctx, m, proto.RoleOwner)
	g.t.Cleanup(func() { close(m.closed) })
	if e := m.call(g.t, "hello", proto.HelloParams{Major: proto.Major}, nil); e != nil {
		g.t.Fatal(e)
	}
	return m
}

// pairKeyed pairs a device whose private keys the test holds.
func (g *grants) pairKeyed(name string, withPasskey bool) *granter {
	g.t.Helper()
	if !withPasskey {
		return g.pairWith(name, nil)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		g.t.Fatal(err)
	}
	return g.pairWith(name, key)
}

// pairWith pairs a device whose passkey is key, or that has none when key is
// nil.
func (g *grants) pairWith(name string, key crypto.Signer) *granter {
	t := g.t
	t.Helper()
	d := &granter{seed: secure.NewSeed()}
	edSeed := secure.NewSeed()
	d.ed = ed25519.NewKeyFromSeed(edSeed)
	signer, err := secure.NewSigner(edSeed)
	if err != nil {
		t.Fatal(err)
	}
	if d.identity, err = secure.NewIdentity(d.seed, signer); err != nil {
		t.Fatal(err)
	}
	pair := map[string]any{"secret": secretOf(g.link()), "name": name}
	if key != nil {
		d.passkey = key
		der, err := x509.MarshalPKIXPublicKey(key.Public())
		if err != nil {
			t.Fatal(err)
		}
		pair["passkey"] = Passkey{ID: "cred-1", PublicKey: b64.EncodeToString(der)}
	}
	conn, h := pipe(t)
	go func() {
		c, _, err := g.host.Accept(context.Background(), h)
		if err == nil {
			g.s.ServePairing(context.Background(), c)
		}
	}()
	c, err := secure.DialPair(context.Background(), conn, d.identity, g.id.Fingerprint(), secure.Timing{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	p := &pairing{c: c}
	body, _ := json.Marshal(map[string]any{"pair": pair})
	p.send(t, string(body))
	if got := p.reply(); got != "pending" {
		t.Fatalf("answered %q", got)
	}
	pending, err := g.s.PendingDevices(g.id.Public())
	if err != nil || len(pending) != 1 {
		t.Fatal(pending, err)
	}
	d.id = pending[0].ID
	return d
}

func (g *grants) owner(name string, withPasskey bool) *granter {
	g.t.Helper()
	d := g.pairKeyed(name, withPasskey)
	fp := d.identity.Fingerprint()
	if _, err := g.s.Verify(context.Background(), b64.EncodeToString(fp[:]), true, Shell); err != nil {
		g.t.Fatal(err)
	}
	if err := g.s.SetRole(d.id, proto.RoleOwner, Shell); err != nil {
		g.t.Fatal(err)
	}
	d.conn = g.connect(g.s.Context(context.Background(), d.identity.Public()))
	return d
}

type forge struct {
	origin, kind, rp string
	flags            byte
	badMLDSA, badEd  bool
	badPasskey       bool
}

// prove asks for a challenge and answers it as the device's browser would.
func (g *grants) prove(d *granter, method, target string, role proto.Role, targetFP []byte, f forge) *proto.GrantProof {
	t := g.t
	t.Helper()
	var ch proto.GrantChallenge
	if e := d.conn.call(t, "devices.grantChallenge", proto.GrantChallengeParams{Method: method, ID: target, Role: role}, &ch); e != nil {
		t.Fatal(e)
	}
	nonce, err := b64.DecodeString(ch.Nonce)
	if err != nil || len(nonce) != 32 || ch.PasskeyID != "cred-1" {
		t.Fatal(ch, err)
	}
	msg := secure.Grant{Host: g.id.Fingerprint(), Device: d.identity.Fingerprint(), Method: method,
		Target: targetFP, Role: string(role), Nonce: nonce}.Message()
	if f.origin == "" {
		f.origin = testOrigin
	}
	if f.kind == "" {
		f.kind = "webauthn.get"
	}
	if f.rp == "" {
		f.rp = "app.example"
	}
	if f.flags == 0 {
		f.flags = 0x05
	}
	sum := sha512.Sum384(msg)
	cd, _ := json.Marshal(map[string]any{"type": f.kind, "challenge": b64.EncodeToString(sum[:]), "origin": f.origin})
	rp := sha256.Sum256([]byte(f.rp))
	auth := append(rp[:], f.flags, 0, 0, 0, 1)
	cdh := sha256.Sum256(cd)
	signed := sha256.Sum256(append(append([]byte{}, auth...), cdh[:]...))
	if f.badPasskey {
		signed[0] ^= 1
	}
	// What an authenticator signs for each algorithm: ES256 an ASN.1 ECDSA
	// signature, RS256 RSASSA-PKCS1-v1_5, both over SHA-256.
	var sig []byte
	switch k := d.passkey.(type) {
	case *ecdsa.PrivateKey:
		sig, err = ecdsa.SignASN1(rand.Reader, k, signed[:])
	case *rsa.PrivateKey:
		sig, err = rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, signed[:])
	}
	if err != nil {
		t.Fatal(err)
	}
	ml, err := secure.SignGrant(d.seed, msg)
	if err != nil {
		t.Fatal(err)
	}
	ed := ed25519.Sign(d.ed, msg)
	if f.badMLDSA {
		ml[0] ^= 1
	}
	if f.badEd {
		ed[0] ^= 1
	}
	return &proto.GrantProof{Nonce: ch.Nonce, AuthenticatorData: b64.EncodeToString(auth), ClientDataJSON: b64.EncodeToString(cd),
		Signature: b64.EncodeToString(sig), MLDSASignature: b64.EncodeToString(ml), Ed25519Signature: b64.EncodeToString(ed)}
}

func (g *grants) role(id string) proto.Role {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return g.s.findLocked(id).Role
}

// watcher is a verified Watch device to grant things to.
func (g *grants) watcher() (string, []byte) {
	dev, id := g.device("Tablet", proto.RoleWatch)
	fp := dev.Fingerprint()
	return id, fp[:]
}

func refused(e *proto.Error) bool { return e != nil && e.Code == proto.CodeForbidden }

func TestGrantRaisesARoleOnceWithProof(t *testing.T) {
	g := grantSetup(t)
	boss := g.owner("Phone", true)
	id, fp := g.watcher()

	raise := proto.SetRoleParams{ID: id, Role: proto.RoleOwner}
	if e := boss.conn.call(t, "devices.setRole", raise, nil); !refused(e) {
		t.Fatal("without proof:", e)
	}
	raise.Grant = g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})
	if e := boss.conn.call(t, "devices.setRole", raise, nil); e != nil || g.role(id) != proto.RoleOwner {
		t.Fatal(e)
	}
	// Lowering needs none, and the used nonce does not raise it again.
	if e := boss.conn.call(t, "devices.setRole", proto.SetRoleParams{ID: id, Role: proto.RoleWatch}, nil); e != nil {
		t.Fatal(e)
	}
	if e := boss.conn.call(t, "devices.setRole", raise, nil); !refused(e) || g.role(id) != proto.RoleWatch {
		t.Fatal("nonce reused:", e)
	}
}

func TestGrantRefusals(t *testing.T) {
	g := grantSetup(t)
	boss := g.owner("Phone", true)
	id, fp := g.watcher()
	for name, f := range map[string]forge{
		"origin":            {origin: "https://evil.example"},
		"type":              {kind: "webauthn.create"},
		"relying party":     {rp: "evil.example"},
		"user not verified": {flags: 0x01},
		"user not present":  {flags: 0x04},
		"passkey signature": {badPasskey: true},
		"ML-DSA signature":  {badMLDSA: true},
		"Ed25519 signature": {badEd: true},
	} {
		p := proto.SetRoleParams{ID: id, Role: proto.RoleOwner, Grant: g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, f)}
		if e := boss.conn.call(t, "devices.setRole", p, nil); !refused(e) || g.role(id) != proto.RoleWatch {
			t.Fatal(name, e)
		}
	}

	// A nonce made on another connection.
	other := g.connect(g.s.Context(context.Background(), boss.identity.Public()))
	proof := g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})
	if e := other.call(t, "devices.setRole", proto.SetRoleParams{ID: id, Role: proto.RoleOwner, Grant: proof}, nil); !refused(e) {
		t.Fatal("other connection:", e)
	}
	// For another target.
	id2, _ := func() (string, []byte) {
		dev, i := g.device("Second tablet", proto.RoleWatch)
		f := dev.Fingerprint()
		return i, f[:]
	}()
	proof = g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})
	if e := boss.conn.call(t, "devices.setRole", proto.SetRoleParams{ID: id2, Role: proto.RoleOwner, Grant: proof}, nil); !refused(e) {
		t.Fatal("other target:", e)
	}
	// For another method.
	proof = g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})
	if e := boss.conn.call(t, "devices.startPairing", proto.StartPairingParams{Grant: proof}, nil); !refused(e) {
		t.Fatal("other method:", e)
	}
	// Expired.
	proof = g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})
	g.s.mu.Lock()
	g.s.nonces[proof.Nonce].expires = time.Now().Add(-time.Second)
	g.s.mu.Unlock()
	if e := boss.conn.call(t, "devices.setRole", proto.SetRoleParams{ID: id, Role: proto.RoleOwner, Grant: proof}, nil); !refused(e) {
		t.Fatal("expired:", e)
	}
	// A revoked caller's unused nonces go with it.
	proof = g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})
	if _, err := g.s.Revoke(context.Background(), boss.id, Shell); err != nil {
		t.Fatal(err)
	}
	if e := boss.conn.call(t, "devices.setRole", proto.SetRoleParams{ID: id2, Role: proto.RoleOwner, Grant: proof}, nil); !refused(e) {
		t.Fatal("revoked:", e)
	}
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	if len(g.s.nonces) != 0 {
		t.Fatal("nonces kept:", len(g.s.nonces))
	}
}

func TestGrantNeedsAPasskey(t *testing.T) {
	g := grantSetup(t)
	boss := g.owner("Phone", false)
	e := boss.conn.call(t, "devices.grantChallenge", proto.GrantChallengeParams{Method: "devices.startPairing"}, nil)
	if !refused(e) {
		t.Fatal(e)
	}
}

func TestGrantLinkAndVerify(t *testing.T) {
	g := grantSetup(t)
	boss := g.owner("Phone", true)
	var link proto.PairingLink
	p := proto.StartPairingParams{Grant: g.prove(boss, "devices.startPairing", "", "", nil, forge{})}
	if e := boss.conn.call(t, "devices.startPairing", p, &link); e != nil || link.URL == "" {
		t.Fatal(e)
	}
	// A device waiting to be verified, from a link made at the machine.
	waiting := g.pairKeyed("New laptop", false)
	fp := waiting.identity.Fingerprint()
	v := proto.VerifyParams{Fingerprint: b64.EncodeToString(fp[:]), Yes: true}
	if e := boss.conn.call(t, "devices.verify", v, nil); !refused(e) {
		t.Fatal("verified without proof:", e)
	}
	v.Grant = g.prove(boss, "devices.verify", waiting.id, proto.RoleWatch, fp[:], forge{})
	if e := boss.conn.call(t, "devices.verify", v, nil); e != nil {
		t.Fatal(e)
	}
	// Refusing needs none.
	waiting = g.pairKeyed("Stranger", false)
	fp = waiting.identity.Fingerprint()
	if e := boss.conn.call(t, "devices.verify", proto.VerifyParams{Fingerprint: b64.EncodeToString(fp[:])}, nil); e != nil {
		t.Fatal(e)
	}
}

func TestThisComputerGrantsWithoutProof(t *testing.T) {
	g := grantSetup(t)
	local := g.connect(Local(context.Background()))
	id, _ := g.watcher()
	if e := local.call(t, "devices.setRole", proto.SetRoleParams{ID: id, Role: proto.RoleOwner}, nil); e != nil || g.role(id) != proto.RoleOwner {
		t.Fatal(e)
	}
	// A connection with neither mark is nobody.
	nobody := g.connect(context.Background())
	if e := nobody.call(t, "devices.setRole", proto.SetRoleParams{ID: id, Role: proto.RoleWatch}, nil); !refused(e) {
		t.Fatal(e)
	}
}

// Hammering with bad proofs writes one line and then a count, so older entries
// are not rotated away.
func TestGrantRefusalsAreCounted(t *testing.T) {
	g := grantSetup(t)
	boss := g.owner("Phone", true)
	id, _ := g.watcher()
	for range 5 {
		if e := boss.conn.call(t, "devices.setRole", proto.SetRoleParams{ID: id, Role: proto.RoleOwner}, nil); !refused(e) {
			t.Fatal(e)
		}
	}
	lines, err := g.s.audit.List(Filter{Action: ActionRefused})
	if err != nil || len(lines) != 1 {
		t.Fatal(len(lines), err)
	}
	g.s.audit.Close()
	lines, err = g.s.audit.List(Filter{Action: ActionRefused})
	if err != nil || len(lines) != 2 || lines[0].Count != 4 {
		t.Fatal(lines, err)
	}
}

func TestGrantByADemotedCaller(t *testing.T) {
	g := grantSetup(t)
	boss := g.owner("Phone", true)
	g.owner("Desk", true)
	id, fp := g.watcher()
	proof := g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})
	if err := g.s.SetRole(boss.id, proto.RoleWatch, Shell); err != nil {
		t.Fatal(err)
	}
	e := boss.conn.call(t, "devices.setRole", proto.SetRoleParams{ID: id, Role: proto.RoleOwner, Grant: proof}, nil)
	if !refused(e) || g.role(id) != proto.RoleWatch {
		t.Fatal(e)
	}
}

// A revoke lands wholly before or wholly after a grant: a refused one changed
// nothing, and none gets through once the revoke has returned.
func TestRevokeRacingAGrant(t *testing.T) {
	for range 10 {
		g := grantSetup(t)
		boss := g.owner("Phone", true)
		id, fp := g.watcher()
		p := proto.SetRoleParams{ID: id, Role: proto.RoleOwner, Grant: g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})}
		later := proto.SetRoleParams{ID: id, Role: proto.RoleOwner, Grant: g.prove(boss, "devices.setRole", id, proto.RoleOwner, fp, forge{})}
		revoked := make(chan error, 1)
		go func() {
			_, err := g.s.Revoke(context.Background(), boss.id, Shell)
			revoked <- err
		}()
		e := boss.conn.call(t, "devices.setRole", p, nil)
		if err := <-revoked; err != nil {
			t.Fatal(err)
		}
		if got := g.role(id); (e == nil) != (got == proto.RoleOwner) {
			t.Fatal(e, got)
		}
		before := g.role(id)
		if e := boss.conn.call(t, "devices.setRole", later, nil); !refused(e) || g.role(id) != before {
			t.Fatal("after the revoke:", e)
		}
	}
}

func TestGrantWithAnRS256Passkey(t *testing.T) {
	g := grantSetup(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	boss := g.pairWith("Windows laptop", key)
	fp := boss.identity.Fingerprint()
	if _, err := g.s.Verify(context.Background(), b64.EncodeToString(fp[:]), true, Shell); err != nil {
		t.Fatal(err)
	}
	if err := g.s.SetRole(boss.id, proto.RoleOwner, Shell); err != nil {
		t.Fatal(err)
	}
	boss.conn = g.connect(g.s.Context(context.Background(), boss.identity.Public()))
	id, target := g.watcher()

	raise := proto.SetRoleParams{ID: id, Role: proto.RoleOwner}
	raise.Grant = g.prove(boss, "devices.setRole", id, proto.RoleOwner, target, forge{badPasskey: true})
	if e := boss.conn.call(t, "devices.setRole", raise, nil); !refused(e) || g.role(id) != proto.RoleWatch {
		t.Fatal("bad RS256 signature:", e)
	}
	raise.Grant = g.prove(boss, "devices.setRole", id, proto.RoleOwner, target, forge{})
	if e := boss.conn.call(t, "devices.setRole", raise, nil); e != nil || g.role(id) != proto.RoleOwner {
		t.Fatal(e)
	}
}

func TestPasskeyKeysTheHostTakes(t *testing.T) {
	spki := func(pub any) *Passkey {
		der, err := x509.MarshalPKIXPublicKey(pub)
		if err != nil {
			t.Fatal(err)
		}
		return &Passkey{ID: "k", PublicKey: b64.EncodeToString(der)}
	}
	es, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	es384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	rs, _ := rsa.GenerateKey(rand.Reader, 2048)
	weak, _ := rsa.GenerateKey(rand.Reader, 1024)
	for _, c := range []struct {
		name string
		key  *Passkey
		ok   bool
	}{
		{"ES256", spki(&es.PublicKey), true},
		{"RS256 2048", spki(&rs.PublicKey), true},
		{"P-384", spki(&es384.PublicKey), false},
		{"RSA 1024", spki(&weak.PublicKey), false},
	} {
		if _, err := passkeyVerifier(c.key); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
