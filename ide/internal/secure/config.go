package secure

import (
	"crypto/mldsa"
	"crypto/tls"
	"errors"
	"fmt"
	"slices"
)

// Protocol names. The number is the channel version.
const (
	ALPN     = "flockdeck/1"
	ALPNPair = "flockdeck-pair/1"
)

const serverName = "flockdeck" // travels in clear, so never the machine

const group = tls.SecP384r1MLKEM1024

// baseConfig is what both ends share of section 4.1. Go's chain verification
// is off at both ends, and VerifyConnection replaces it.
func baseConfig(id *Identity, verify func(tls.ConnectionState) error) *tls.Config {
	return &tls.Config{
		MinVersion:                  tls.VersionTLS13,
		MaxVersion:                  tls.VersionTLS13,
		CurvePreferences:            []tls.CurveID{group},
		Certificates:                []tls.Certificate{id.cert},
		SessionTicketsDisabled:      true,
		DynamicRecordSizingDisabled: true,
		VerifyConnection:            verify,
	}
}

func clientConfig(id *Identity, alpn string, verify func(tls.ConnectionState) error) *tls.Config {
	c := baseConfig(id, verify)
	c.ServerName = serverName
	c.NextProtos = []string{alpn}
	c.InsecureSkipVerify = true // replaced by verify
	return c
}

func serverConfig(id *Identity, alpns []string, verify func(tls.ConnectionState) error) *tls.Config {
	c := baseConfig(id, verify)
	c.NextProtos = alpns
	c.ClientAuth = tls.RequireAnyClientCert // replaced by verify
	return c
}

// checkState holds rules 1 to 5 of section 4.2 and returns the peer's ML-DSA
// public key. alpns are those this side asked for or serves.
//
// It runs before the peer has proved it holds the key, so it, and anything
// else called from VerifyConnection, may only refuse.
func checkState(cs tls.ConnectionState, alpns []string, suites []uint16) ([]byte, error) {
	if cs.Version != tls.VersionTLS13 {
		return nil, refuse(ReasonVersion, fmt.Errorf("version %#x", cs.Version))
	}
	if cs.CurveID != group {
		return nil, refuse(ReasonGroup, fmt.Errorf("group %v", cs.CurveID))
	}
	if !slices.Contains(suites, cs.CipherSuite) {
		return nil, refuse(ReasonSuite, fmt.Errorf("suite %s", tls.CipherSuiteName(cs.CipherSuite)))
	}
	// Go accepts an empty result at both ends.
	if cs.NegotiatedProtocol == "" || !slices.Contains(alpns, cs.NegotiatedProtocol) {
		return nil, refuse(ReasonALPN, fmt.Errorf("protocol %q", cs.NegotiatedProtocol))
	}
	if len(cs.PeerCertificates) != 1 {
		return nil, refuse(ReasonCert, fmt.Errorf("%d certificates", len(cs.PeerCertificates)))
	}
	key, ok := cs.PeerCertificates[0].PublicKey.(*mldsa.PublicKey)
	if !ok || key.Parameters() != mldsa.MLDSA87() {
		return nil, refuse(ReasonCert, errors.New("the key is not ML-DSA-87"))
	}
	return key.Bytes(), nil
}
