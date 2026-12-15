package secure

import (
	"bytes"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const exporterLabel = "EXPORTER-flockdeck-ide-binding-v1"

const (
	signerDevice = "device"
	signerHost   = "host"
)

type bindingMsg struct {
	Sig     string  `json:"sig"`
	Ed25519 *string `json:"ed25519,omitempty"`
}

var b64 = base64.RawURLEncoding

// errBinding is a second signature that is missing, malformed or wrong.
var errBinding = errors.New("secure: bad binding")

// session is the finished handshake that the bindings sign.
type session struct {
	tc                   *tls.Conn
	alpn                 string
	exporter             []byte
	hostCert, deviceCert []byte
}

func newSession(tc *tls.Conn, id *Identity, isHost bool) (*session, error) {
	cs := tc.ConnectionState()
	exp, err := cs.ExportKeyingMaterial(exporterLabel, nil, 32)
	if err != nil {
		return nil, err
	}
	s := &session{tc: tc, alpn: cs.NegotiatedProtocol, exporter: exp,
		hostCert: id.der(), deviceCert: cs.PeerCertificates[0].Raw}
	if !isHost {
		s.hostCert, s.deviceCert = s.deviceCert, s.hostCert
	}
	return s, nil
}

// readJSON reads one setup record, which must be one JSON object with no field
// that out does not have. Keepalives are passed over.
func readJSON(r io.Reader, out any) error {
	var b []byte
	for len(b) == 0 {
		var err error
		if b, err = readRecord(r, maxSetup); err != nil {
			return err
		}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return fmt.Errorf("%w: %v", ErrRecord, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("%w: more than one object", ErrRecord)
	}
	return nil
}

func writeJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	rec, err := encodeRecord(b, maxSetup)
	if err != nil {
		return err
	}
	_, err = w.Write(rec)
	return err
}

func (s *session) message(role string) []byte {
	return bindingMessage(role, s.alpn, s.exporter, s.hostCert, s.deviceCert)
}

// send writes this side's second signature, with the public key on a pairing
// connection, where the peer does not have it yet.
func (s *session) send(role string, signer Signer) error {
	sig, err := signer.SignBinding(s.message(role))
	if err != nil {
		return err
	}
	m := bindingMsg{Sig: b64.EncodeToString(sig)}
	if s.alpn == ALPNPair {
		k := b64.EncodeToString(signer.Public())
		m.Ed25519 = &k
	}
	return writeJSON(s.tc, m)
}

// receive reads and verifies the peer's signature and returns the key it was
// verified with. pinned is that key on a paired connection and unused on a
// pairing one.
func (s *session) receive(role string, pinned []byte) ([]byte, error) {
	return readBinding(s.tc, s.alpn == ALPNPair, pinned, s.message(role))
}

// readBinding reads a peer's binding record and verifies its signature over
// message: with the key the record carries on a pairing connection, else with
// pinned.
func readBinding(r io.Reader, pairing bool, pinned, message []byte) ([]byte, error) {
	var m bindingMsg
	if err := readJSON(r, &m); err != nil {
		if errors.Is(err, ErrRecord) {
			err = fmt.Errorf("%w: %w", errBinding, err)
		}
		return nil, err
	}
	key := pinned
	if pairing {
		if m.Ed25519 == nil {
			return nil, fmt.Errorf("%w: no key", errBinding)
		}
		var err error
		if key, err = b64.DecodeString(*m.Ed25519); err != nil {
			return nil, fmt.Errorf("%w: the key is not base64url", errBinding)
		}
	} else if m.Ed25519 != nil {
		return nil, fmt.Errorf("%w: it carries a key", errBinding)
	}
	sig, err := b64.DecodeString(m.Sig)
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, message, sig) {
		return nil, fmt.Errorf("%w: wrong signature", errBinding)
	}
	return key, nil
}
