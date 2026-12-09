package api

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// HasBearer reports whether the request carries token in its Authorization
// header, compared in constant time. An empty token matches nothing.
func HasBearer(r *http.Request, token string) bool {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token != "" && subtle.ConstantTimeCompare([]byte(given), []byte(token)) == 1
}

// LoopbackEndpoint reports whether a URL handed to a child process points at
// this computer, so that its token goes nowhere else.
func LoopbackEndpoint(url string) bool {
	return strings.HasPrefix(url, "http://127.0.0.1:") || strings.HasPrefix(url, "http://[::1]:")
}
