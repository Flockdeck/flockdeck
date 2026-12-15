package trust

// Grants from an Owner device (section 6.4). A local connection holds the host
// token and needs no proof. A device re-confirms each grant with its passkey
// and signs it with both identity keys. This stops accidents. It is not a
// security boundary (ide/docs/channel.md, section 6.5).

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/qrcode"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

const (
	challengeTTL = 2 * time.Minute
	// maxChallenges bounds what one device can leave unused.
	maxChallenges = 8

	methodStartPairing = "devices.startPairing"
	methodVerify       = "devices.verify"
	methodSetRole      = "devices.setRole"
)

// challenge is what a nonce is good for.
type challenge struct {
	conn    *api.Conn
	device  string
	method  string
	target  []byte // fingerprint; empty for a link
	role    proto.Role
	nonce   []byte
	expires time.Time
}

// GrantOptions is what the grant methods need from the running host.
type GrantOptions struct {
	// Host gives the host's identity keys, empty before remote access.
	Host func() secure.PublicKeys
	// Origin is the client's, as set on this machine, or "" with remote off.
	// Nothing the relay or a client sends changes it.
	Origin func() string
}

func (s *Store) forgetChallengesLocked(device string) {
	for k, c := range s.nonces {
		if c.device == device || !s.now().Before(c.expires) {
			delete(s.nonces, k)
		}
	}
}

// newChallenge makes a nonce for one grant by a device with a passkey.
func (s *Store) newChallenge(conn *api.Conn, by, method, targetID string, role proto.Role) (proto.GrantChallenge, error) {
	var none proto.GrantChallenge
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.usableLocked(); err != nil {
		return none, err
	}
	if !s.isOwnerLocked(by) {
		return none, ErrNotAllowed
	}
	c := &challenge{conn: conn, device: by, method: method, role: role, nonce: random(32), expires: s.now().Add(challengeTTL)}
	switch method {
	case methodStartPairing:
		if targetID != "" || role != "" {
			return none, api.Errorf(proto.CodeInvalid, "a link has no target or role")
		}
	case methodVerify, methodSetRole:
		d := s.findLocked(targetID)
		if d == nil {
			return none, ErrNoDevice
		}
		// A verified device starts as Watch.
		if role != proto.RoleOwner && role != proto.RoleWatch || method == methodVerify && role != proto.RoleWatch {
			return none, api.Errorf(proto.CodeInvalid, "that role cannot be given here")
		}
		// Its code is compared at the computer, which needs no grant.
		if method == methodSetRole && role == proto.RoleOwner && !d.codeChecked() {
			return none, ErrOwnerAtComputer
		}
		fp := d.keys().Fingerprint()
		c.target = fp[:]
	default:
		return none, api.Errorf(proto.CodeInvalid, "that method takes no grant")
	}
	key := s.findLocked(by).Passkey
	if key == nil {
		return none, api.Errorf(proto.CodeForbidden, "this device paired without a passkey, so it cannot approve this. Do it on the computer itself.")
	}
	held := 0
	for k, x := range s.nonces {
		if !s.now().Before(x.expires) {
			delete(s.nonces, k)
		} else if x.device == by {
			held++
		}
	}
	if held >= maxChallenges {
		return none, ErrTooMany
	}
	n := b64.EncodeToString(c.nonce)
	s.nonces[n] = c
	return proto.GrantChallenge{Nonce: n, PasskeyID: key.ID}, nil
}

// confirm checks a device's proof for exactly this grant and uses up its
// nonce, whether or not it passes. The caller then applies the grant through a
// method that reads the caller's role again under the revoke lock.
func (s *Store) confirm(o GrantOptions, conn *api.Conn, by, method string, target []byte, role proto.Role, p *proto.GrantProof) error {
	if by == Shell {
		return nil
	}
	why := s.checkProof(o, conn, by, method, target, role, p)
	if why == "" {
		return nil
	}
	s.audit.Repeated(Entry{DeviceID: by, Action: ActionRefused, Target: method, Outcome: "grant_" + why})
	return api.Errorf(proto.CodeForbidden, "the confirmation was not accepted; nothing was changed")
}

// checkProof returns "" or a reason code for the audit log.
func (s *Store) checkProof(o GrantOptions, conn *api.Conn, by, method string, target []byte, role proto.Role, p *proto.GrantProof) string {
	if p == nil {
		return "no_proof"
	}
	s.mu.Lock()
	c := s.nonces[p.Nonce]
	if c != nil && c.device == by {
		delete(s.nonces, p.Nonce)
	}
	var keys secure.PublicKeys
	var passkey *Passkey
	if d := s.findLocked(by); d != nil {
		keys, passkey = d.keys(), d.Passkey
	}
	s.mu.Unlock()
	switch {
	case c == nil || c.device != by || c.conn != conn:
		return "nonce"
	case !s.now().Before(c.expires):
		return "expired"
	case c.method != method || c.role != role || !bytes.Equal(c.target, target):
		return "other_request"
	case passkey == nil:
		return "no_passkey"
	}
	host := o.Host()
	if len(host.MLDSA) == 0 {
		return "no_identity"
	}
	msg := secure.Grant{Host: host.Fingerprint(), Device: keys.Fingerprint(), Method: method,
		Target: target, Role: string(role), Nonce: c.nonce}.Message()
	var raw [5][]byte
	for i, v := range []string{p.AuthenticatorData, p.ClientDataJSON, p.Signature, p.MLDSASignature, p.Ed25519Signature} {
		b, err := b64.DecodeString(v)
		if err != nil {
			return "encoding"
		}
		raw[i] = b
	}
	if why := checkAssertion(passkey, o.Origin(), msg, raw[0], raw[1], raw[2]); why != "" {
		return why
	}
	if !secure.VerifyGrant(keys, msg, raw[3], raw[4]) {
		return "identity_signature"
	}
	return ""
}

// checkAssertion verifies a WebAuthn assertion over SHA-384 of the grant.
func checkAssertion(key *Passkey, origin string, grant, authData, clientData, sig []byte) string {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return "no_origin"
	}
	var cd struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}
	if json.Unmarshal(clientData, &cd) != nil || cd.Type != "webauthn.get" {
		return "type"
	}
	want := sha512.Sum384(grant)
	if cd.Challenge != b64.EncodeToString(want[:]) {
		return "challenge"
	}
	if cd.Origin != u.Scheme+"://"+u.Host || cd.CrossOrigin {
		return "origin"
	}
	// 32 bytes of relying party hash, the flags and a 4 byte counter.
	if len(authData) < 37 {
		return "authenticator_data"
	}
	if rp := sha256.Sum256([]byte(u.Hostname())); !bytes.Equal(authData[:32], rp[:]) {
		return "relying_party"
	}
	const present, verified = 0x01, 0x04
	if authData[32]&present == 0 || authData[32]&verified == 0 {
		return "user_not_verified"
	}
	verify, err := passkeyVerifier(key)
	if err != nil {
		return "passkey_key"
	}
	cdHash := sha256.Sum256(clientData)
	signed := sha256.Sum256(append(bytes.Clone(authData), cdHash[:]...))
	if !verify(signed[:], sig) {
		return "passkey_signature"
	}
	return ""
}

// minRSABits is the smallest RS256 passkey taken.
const minRSABits = 2048

// passkeyVerifier checks signatures of a passkey's public key, the
// SubjectPublicKeyInfo the browser gave at pairing: ES256 (an ECDSA P-256 key)
// or RS256 (an RSA key, RSASSA-PKCS1-v1_5 with SHA-256), which some Windows
// Hello authenticators offer alone. digest is SHA-256 of what was signed.
func passkeyVerifier(key *Passkey) (func(digest, sig []byte) bool, error) {
	der, err := b64.DecodeString(key.PublicKey)
	if err != nil {
		return nil, err
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	switch pub := parsed.(type) {
	case *ecdsa.PublicKey:
		if pub.Curve != elliptic.P256() {
			return nil, errors.New("an ECDSA passkey has to be on P-256")
		}
		return func(digest, sig []byte) bool { return ecdsa.VerifyASN1(pub, digest, sig) }, nil
	case *rsa.PublicKey:
		if pub.N.BitLen() < minRSABits {
			return nil, fmt.Errorf("an RSA passkey has to be at least %d bits", minRSABits)
		}
		return func(digest, sig []byte) bool { return rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest, sig) == nil }, nil
	}
	return nil, errors.New("not an ES256 or RS256 passkey")
}

func grantError(err error) error {
	switch {
	case errors.Is(err, ErrNoPending):
		return api.Errorf(proto.CodeNotFound, "%v", err)
	case errors.Is(err, ErrChanged):
		return api.Errorf(proto.CodeConflict, "%v", err)
	case errors.Is(err, ErrFull), errors.Is(err, ErrTooMany):
		return api.Errorf(proto.CodeUnavailable, "%v", err)
	}
	return apiError(err)
}

// RegisterGrants adds the methods that make a link, verify and change a role.
func RegisterGrants(srv *api.Server, s *Store, o GrantOptions) {
	srv.Handle("devices.keys", api.Func(func(ctx context.Context, _ *api.Conn, p proto.IDParams) (proto.DeviceKeys, error) {
		var res proto.DeviceKeys
		if _, err := Caller(ctx); err != nil {
			return res, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		d := s.findLocked(p.ID)
		if d == nil {
			return res, apiError(ErrNoDevice)
		}
		res.MLDSA, res.Ed25519 = b64.EncodeToString(d.MLDSA), b64.EncodeToString(d.Ed25519)
		return res, nil
	}))
	srv.Handle("devices.grantChallenge", api.Func(func(ctx context.Context, c *api.Conn, p proto.GrantChallengeParams) (proto.GrantChallenge, error) {
		by, err := Caller(ctx)
		if err != nil {
			return proto.GrantChallenge{}, err
		}
		if by == Shell {
			return proto.GrantChallenge{}, api.Errorf(proto.CodeInvalid, "this computer needs no confirmation")
		}
		res, err := s.newChallenge(c, by, p.Method, p.ID, p.Role)
		return res, grantError(err)
	}))
	srv.Handle(methodStartPairing, api.Func(func(ctx context.Context, c *api.Conn, p proto.StartPairingParams) (proto.PairingLink, error) {
		var res proto.PairingLink
		by, err := Caller(ctx)
		if err != nil {
			return res, err
		}
		if err := s.confirm(o, c, by, methodStartPairing, nil, "", p.Grant); err != nil {
			return res, err
		}
		host, origin := o.Host(), o.Origin()
		if len(host.MLDSA) == 0 || origin == "" {
			return res, api.Errorf(proto.CodeUnavailable, "remote access is off. Turn it on in Settings > Remote and account, then pair")
		}
		link, err := s.StartPairing(ctx, origin, host.Fingerprint(), by)
		if err != nil {
			return res, grantError(err)
		}
		res.URL, res.ExpiresAt = link.URL, stamp(link.Expires)
		// Without a code the link is still shown and can be copied.
		res.QR, _ = qrcode.Rows(link.URL)
		return res, nil
	}))
	srv.Handle(methodVerify, api.Func(func(ctx context.Context, c *api.Conn, p proto.VerifyParams) (proto.Empty, error) {
		by, err := Caller(ctx)
		if err != nil {
			return proto.Empty{}, err
		}
		if p.Yes {
			target, err := b64.DecodeString(p.Fingerprint)
			if err != nil {
				return proto.Empty{}, api.Errorf(proto.CodeInvalid, "bad fingerprint")
			}
			if err := s.confirm(o, c, by, methodVerify, target, proto.RoleWatch, p.Grant); err != nil {
				return proto.Empty{}, err
			}
		}
		// The pairing connection is answered even if this one drops.
		_, err = s.Verify(context.WithoutCancel(ctx), p.Fingerprint, p.Yes, by)
		return proto.Empty{}, grantError(err)
	}))
	srv.Handle(methodSetRole, api.Func(func(ctx context.Context, c *api.Conn, p proto.SetRoleParams) (proto.Empty, error) {
		by, err := Caller(ctx)
		if err != nil {
			return proto.Empty{}, err
		}
		if p.Role != proto.RoleWatch {
			s.mu.Lock()
			d := s.findLocked(p.ID)
			var target []byte
			if d != nil {
				fp := d.keys().Fingerprint()
				target = fp[:]
			}
			s.mu.Unlock()
			if d == nil {
				return proto.Empty{}, apiError(ErrNoDevice)
			}
			if err := s.confirm(o, c, by, methodSetRole, target, p.Role, p.Grant); err != nil {
				return proto.Empty{}, err
			}
		}
		return proto.Empty{}, grantError(s.SetRole(p.ID, p.Role, by, p.Fingerprint))
	}))
}
