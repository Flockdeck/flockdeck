//go:build !js

package secure

import "crypto/tls"

// allowedSuites is rule 3 of section 4.2 for a native program.
var allowedSuites = []uint16{tls.TLS_CHACHA20_POLY1305_SHA256, tls.TLS_AES_256_GCM_SHA384, tls.TLS_AES_128_GCM_SHA256}
