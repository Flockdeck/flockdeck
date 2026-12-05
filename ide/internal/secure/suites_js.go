package secure

import "crypto/tls"

// allowedSuites is rule 3 of section 4.2 in WebAssembly: Go's AES there is
// table based and its timing depends on the key.
var allowedSuites = []uint16{tls.TLS_CHACHA20_POLY1305_SHA256}
