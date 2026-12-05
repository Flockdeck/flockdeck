// Package secure holds identities, the TLS configuration and the end to end
// channel of ide/docs/channel.md. Section numbers in comments are that
// document's. It builds natively and for js/wasm (ide/wasm).
//
// A Host accepts a tunnel and a device uses Dial or DialPair. Both return only
// once the peer has proved both of its keys, so nothing a caller does with a
// Conn happens before that.
//
// Left to callers: the device list, pairing messages and audit (trust), and
// finishing an old connection's requests when Conn.Replace fires (the client).
package secure
