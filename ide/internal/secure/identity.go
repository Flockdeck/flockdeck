package secure

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"time"
)

// SeedSize is the length of either private key as it is kept.
const SeedSize = 32

// PublicKeys are the two public keys of an identity, as they are pinned.
type PublicKeys struct {
	MLDSA   []byte
	Ed25519 []byte
}

// Equal reports whether both keys are the same.
func (k PublicKeys) Equal(o PublicKeys) bool {
	return bytes.Equal(k.MLDSA, o.MLDSA) && bytes.Equal(k.Ed25519, o.Ed25519)
}

// Signer makes the Ed25519 binding signature. A browser's is a WebCrypto key
// that this program never sees.
type Signer interface {
	Public() ed25519.PublicKey
	SignBinding(message []byte) ([]byte, error)
}

type seedSigner struct{ key ed25519.PrivateKey }

func (s seedSigner) Public() ed25519.PublicKey { return s.key.Public().(ed25519.PublicKey) }

func (s seedSigner) SignBinding(m []byte) ([]byte, error) { return ed25519.Sign(s.key, m), nil }

// NewSigner is the Ed25519 key of a seed.
func NewSigner(seed []byte) (Signer, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("secure: an Ed25519 seed is 32 bytes")
	}
	return seedSigner{ed25519.NewKeyFromSeed(seed)}, nil
}

// Identity is one side's two signing keys and its certificate.
type Identity struct {
	cert   tls.Certificate
	signer Signer
	public PublicKeys
}

// NewSeed is a fresh private key seed.
func NewSeed() []byte {
	b := make([]byte, SeedSize)
	rand.Read(b) // never fails
	return b
}

// NewIdentity builds an identity from the ML-DSA-87 seed and the Ed25519 key.
// The certificate is self-signed; nothing in it but the key is checked.
func NewIdentity(mldsaSeed []byte, signer Signer) (*Identity, error) {
	key, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), mldsaSeed)
	if err != nil {
		return nil, fmt.Errorf("secure: ML-DSA key: %w", err)
	}
	ed := signer.Public()
	if len(ed) != ed25519.PublicKeySize {
		return nil, errors.New("secure: an Ed25519 public key is 32 bytes")
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: serverName},
		NotBefore:    time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC),
		DNSNames:     []string{serverName},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, fmt.Errorf("secure: certificate: %w", err)
	}
	return &Identity{
		cert:   tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		signer: signer,
		public: PublicKeys{MLDSA: key.PublicKey().Bytes(), Ed25519: bytes.Clone(ed)},
	}, nil
}

// Public is what a peer pins.
func (id *Identity) Public() PublicKeys { return id.public }

// Fingerprint names this identity.
func (id *Identity) Fingerprint() Fingerprint { return id.public.Fingerprint() }

func (id *Identity) der() []byte { return id.cert.Certificate[0] }
