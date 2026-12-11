package api

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// HasBearer reports whether the request carries token in its Authorization
// header as "Bearer <token>", compared in constant time. An empty token
// matches nothing, and neither does a header without the "Bearer " scheme.
func HasBearer(r *http.Request, token string) bool {
	given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && token != "" && subtle.ConstantTimeCompare([]byte(given), []byte(token)) == 1
}

// LoopbackEndpoint reports whether a URL handed to a child process points at
// this computer, so that its token goes nowhere else. It is read the way the
// HTTP client will read it: a prefix check passed
// "http://127.0.0.1:1@evil.example/", whose host is evil.example. The callers
// add the query themselves, so the URL may not carry one.
func LoopbackEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Opaque != "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	host, port := u.Hostname(), u.Port()
	if host != "127.0.0.1" && host != "::1" {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535 && u.Host == net.JoinHostPort(host, port)
}
