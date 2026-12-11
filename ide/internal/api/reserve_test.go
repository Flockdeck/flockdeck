package api

import (
	"net/http/httptest"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestReserveHoldsEachLimit(t *testing.T) {
	s := New(Options{})
	conn := func(role proto.Role) *Conn { return &Conn{srv: s, role: role} }
	mustReserve := func(c *Conn, n int64) func() {
		t.Helper()
		release, err := c.Reserve(n)
		if err != nil {
			t.Fatalf("Reserve(%d): %v", n, err)
		}
		return release
	}
	refused := func(c *Conn, n int64, why string) {
		t.Helper()
		if _, err := c.Reserve(n); err == nil {
			t.Errorf("Reserve(%d) was allowed past %s", n, why)
		}
	}

	// One connection.
	a := conn(proto.RoleOwner)
	release := mustReserve(a, maxHeldPerConn)
	refused(a, 1, "the connection's limit")
	release()
	release() // a second call gives back nothing more
	mustReserve(a, maxHeldPerConn)()
	if a.held != 0 || s.held != 0 {
		t.Fatalf("after release: held %d, server %d", a.held, s.held)
	}

	// Watch devices between them, while an owner still has room.
	w1, w2 := conn(proto.RoleWatch), conn(proto.RoleWatch)
	mustReserve(w1, maxHeldWatch/2)
	mustReserve(w2, maxHeldWatch/2)
	refused(conn(proto.RoleWatch), 1, "the watch devices' limit")
	mustReserve(conn(proto.RoleOwner), 1)

	// Every connection together.
	for s.held+maxHeldPerConn <= maxHeld {
		mustReserve(conn(proto.RoleOwner), maxHeldPerConn)
	}
	refused(conn(proto.RoleOwner), maxHeld-s.held+1, "the host's limit")
}

func TestHasBearer(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Authorization", "Bearer secret")
	if !HasBearer(r, "secret") || HasBearer(r, "other") {
		t.Error("the token is not compared")
	}
	for _, header := range []string{"secret", "Basic secret", "Bearer  secret", "bearer secret"} {
		r.Header.Set("Authorization", header)
		if HasBearer(r, "secret") {
			t.Errorf("%q was taken as the bearer token", header)
		}
	}
	r.Header.Del("Authorization")
	if HasBearer(r, "") {
		t.Error("an empty token matched a request without one")
	}
}

// The token is sent to whatever the endpoint names, so anything that a URL
// parser would read as another host is refused.
func TestLoopbackEndpoint(t *testing.T) {
	for url, want := range map[string]bool{
		"http://127.0.0.1:4000/hook":             true,
		"http://[::1]:4000/hook":                 true,
		"http://127.0.0.1:4000":                  true,
		"http://127.0.0.1.example.com/":          false,
		"https://127.0.0.1:4000/":                false,
		"http://localhost:4000/":                 false,
		"http://10.0.0.1:4000/":                  false,
		"http://127.0.0.1:1@evil.example/":       false,
		"http://127.0.0.1:4000@evil.example:80/": false,
		"http://[::1]:1@evil.example/":           false,
		"http://127.0.0.1/hook":                  false,
		"http://127.0.0.1:/hook":                 false,
		"http://127.0.0.1:0/hook":                false,
		"http://127.0.0.1:4000x/hook":            false,
		"http://127.0.0.1:4000/hook?next=1":      false,
		"http://127.0.0.1:4000/hook#frag":        false,
		"http://127.0.0.1:4000\\@evil.example/":  false,
		"http://127.0.0.1:4000/hook\n":           false,
		"":                                       false,
	} {
		if got := LoopbackEndpoint(url); got != want {
			t.Errorf("LoopbackEndpoint(%q) = %v", url, got)
		}
	}
}
