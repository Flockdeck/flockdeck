//go:build js && wasm

// Command wasm is ide/internal/secure for the browser. It sets
// globalThis.flockdeckSecure and then calls globalThis.flockdeckSecureReady,
// if there is one. Bytes cross as Uint8Array.
//
//	newSeed()                           a fresh 32-byte seed
//	publicKeys(seed, ed25519Public)     {mldsa, ed25519, fingerprint}
//	fingerprint({mldsa, ed25519})       48 bytes
//	safetyCode(hostKeys, deviceKeys)    eight strings of five digits
//	grantMessage({host, device, method, target, role, nonce})
//	signGrant(seed, message)            the ML-DSA signature of a grant
//	backoff()                           {delay(): ms, ended(readyMs)}
//	dial({..., host: {mldsa, ed25519}}) flockdeck/1
//	dialPair({..., fingerprint})        flockdeck-pair/1
//	dialEmailPair({...})                flockdeck-pair/1, host keys from the handshake
//
// dial, dialPair and dialEmailPair take {seed, ed25519Public, sign(message), send(bytes),
// close()}: sign is WebCrypto's Ed25519 and may return a promise; send and
// close are the tunnel after the relay has said ready. They return {push(bytes),
// end(), abort(), channel}: the caller feeds what the tunnel receives to push
// and calls end when it closes. channel resolves to {role, host, read(),
// write(bytes), close(), replace, closed}. read must be called all the time.
// Failures are Errors whose code is host_key, version, refused, pending,
// protocol or aborted; none of them is a reason to delete keys.
package main
