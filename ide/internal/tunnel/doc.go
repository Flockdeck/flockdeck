// Package tunnel dials out to the relay: it keeps the host's control
// connection, route set and pairing rendezvous there, and for each tunnel the
// relay offers it runs the end to end channel of package secure and hands the
// accepted connection to the API with its role. Section numbers in comments are
// those of ide/docs/channel.md.
//
// Nothing the relay says decides who is admitted or what they may do. That is
// the TLS certificate, the binding and the device list.
//
// The device list, pairing messages and audit are the caller's (Config).
package tunnel
