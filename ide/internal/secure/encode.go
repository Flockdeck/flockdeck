package secure

import (
	"crypto/sha512"
	"encoding/binary"
	"fmt"
)

// FingerprintSize is the length of a fingerprint (SHA-384).
const FingerprintSize = sha512.Size384

// Fingerprint names an identity: both public keys together.
type Fingerprint [FingerprintSize]byte

// lp joins each part behind its length as 4 bytes big endian.
func lp(parts ...[]byte) []byte {
	var b []byte
	for _, p := range parts {
		b = binary.BigEndian.AppendUint32(b, uint32(len(p)))
		b = append(b, p...)
	}
	return b
}

// Fingerprint is that of section 3.
func (k PublicKeys) Fingerprint() Fingerprint {
	return sha512.Sum384(lp([]byte("flockdeck-ide/1 identity"), k.MLDSA, k.Ed25519))
}

// SafetyCode is the eight groups of five digits of section 5.3.
func SafetyCode(host, device PublicKeys) [8]string {
	d := sha512.Sum384(lp([]byte("flockdeck-ide/1 safety code"),
		host.MLDSA, host.Ed25519, device.MLDSA, device.Ed25519))
	var out [8]string
	for i := range out {
		var n uint64
		for _, c := range d[5*i : 5*i+5] {
			n = n<<8 | uint64(c)
		}
		out[i] = fmt.Sprintf("%05d", n%100000)
	}
	return out
}

// bindingMessage is what the second signature of section 4.4 covers.
func bindingMessage(signer, alpn string, exporter, hostCert, deviceCert []byte) []byte {
	h, d := sha512.Sum384(hostCert), sha512.Sum384(deviceCert)
	return lp([]byte("flockdeck-ide/1 binding"), []byte(signer), []byte(alpn), exporter, h[:], d[:])
}

// Grant is a re-confirmation of section 6.4. Target and Role are empty for a
// link.
type Grant struct {
	Host, Device Fingerprint
	Method       string
	Target       []byte
	Role         string
	Nonce        []byte
}

// Message is the bytes both ends form and the device signs.
func (g Grant) Message() []byte {
	return lp([]byte("flockdeck-ide/1 grant"), g.Host[:], g.Device[:],
		[]byte(g.Method), g.Target, []byte(g.Role), g.Nonce)
}
