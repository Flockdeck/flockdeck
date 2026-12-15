package secure

import "errors"

// Reason is why a connection was refused: a fixed code for the audit log,
// never text from the peer or the relay (section 7).
type Reason string

// Reasons a host refuses a connection.
const (
	ReasonBusy      Reason = "busy"    // too many connections not yet accepted
	ReasonTimeout   Reason = "timeout" // no verified binding in time
	ReasonHandshake Reason = "handshake"
	ReasonVersion   Reason = "tls_version"
	ReasonGroup     Reason = "tls_group"
	ReasonSuite     Reason = "tls_suite"
	ReasonALPN      Reason = "alpn"
	ReasonCert      Reason = "certificate"
	ReasonUnknown   Reason = "unknown_key"
	ReasonBinding   Reason = "binding"
	ReasonNoPairing Reason = "no_pairing"
	ReasonDevices   Reason = "device_list" // the list would not admit it
	ReasonStated    Reason = "stated_key"  // not the key the relay stated for a pairing by email
)

// Refusal is a connection that was not accepted. Claimed is the ML-DSA key the
// peer showed, if it got that far; it may not hold the private half.
type Refusal struct {
	Reason  Reason
	Claimed []byte
	Err     error
}

func (r *Refusal) Error() string {
	s := "secure: refused: " + string(r.Reason)
	if r.Err != nil {
		s += ": " + r.Err.Error()
	}
	return s
}

func (r *Refusal) Unwrap() error { return r.Err }

func refuse(reason Reason, err error) *Refusal { return &Refusal{Reason: reason, Err: err} }

// What a device is told, for the table of section 4.8. None of them is a
// reason to delete keys: a relay can cause any of them.
var (
	// ErrHostKey: this is not the machine that was paired. Do not retry.
	ErrHostKey = errors.New("secure: the machine's key is not the pinned one")
	// ErrVersion: the host serves no protocol this client offers. The alert is
	// not authenticated, so it is advice only.
	ErrVersion = errors.New("secure: the machine does not serve this protocol version")
	// ErrRefused: the host closed during or just after the handshake.
	ErrRefused = errors.New("secure: the machine refused this device")
)

// ErrPending is both ends' answer for a paired device that is not verified. It
// has been told so and the connection is closed.
var ErrPending = errors.New("secure: the device is not verified yet")
