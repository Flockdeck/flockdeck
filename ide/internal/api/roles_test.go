package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A watch connection is refused every method that needs Owner, and no handler
// of such a method runs. The server is built from proto.Methods, so a method
// added there without the right Need fails here or in the proto method table.
func TestWatchRefusedEveryOwnerMethod(t *testing.T) {
	var mu sync.Mutex
	ran := map[string]bool{}
	refused := map[string]bool{}
	s := New(Options{Machine: "m", OnForbidden: func(r proto.Role, m string) {
		if r != proto.RoleWatch {
			t.Errorf("%s refused for role %q", m, r)
		}
		mu.Lock()
		refused[m] = true
		mu.Unlock()
	}})
	for _, m := range proto.Methods {
		if m.Name == "hello" {
			continue
		}
		s.Handle(m.Name, func(context.Context, *Conn, json.RawMessage) (any, error) {
			mu.Lock()
			ran[m.Name] = true
			mu.Unlock()
			return proto.Empty{}, nil
		})
	}
	watch, _ := connect(t, s, proto.RoleWatch)
	watch.hello()
	owner, _ := connect(t, s, proto.RoleOwner)
	owner.hello()
	for _, m := range proto.Methods {
		if m.Name == "hello" {
			continue
		}
		res := watch.call(m.Name, nil)
		got := code(res)
		if m.Need == proto.RoleOwner {
			if got != proto.CodeForbidden {
				t.Errorf("watch calling %s (needs owner): %q", m.Name, got)
			} else if res.Error.Reason != proto.ReasonWatchOnly {
				// A client knows the refusal by its reason, not its words.
				t.Errorf("watch calling %s: reason %q", m.Name, res.Error.Reason)
			}
			mu.Lock()
			if ran[m.Name] || !refused[m.Name] {
				t.Errorf("%s: handler ran=%v, refusal reported=%v", m.Name, ran[m.Name], refused[m.Name])
			}
			mu.Unlock()
		} else if got == proto.CodeForbidden {
			t.Errorf("watch calling %s (needs watch) was refused", m.Name)
		}
		if got := code(owner.call(m.Name, nil)); got == proto.CodeForbidden {
			t.Errorf("owner calling %s was refused", m.Name)
		}
	}
}

func TestLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost:80":          true,
		"127.0.0.1:8080":        true,
		"[::1]:8080":            true,
		"127.0.0.2:1":           true,
		"evil.example:80":       false,
		"localhost.evil.test:1": false,
		"10.0.0.5:80":           false,
		"localhost":             false, // no port: not a Host the browser sends for ws
		"":                      false,
		"127.0.0.1.evil.test:1": false,
	} {
		if got := LoopbackHost(host); got != want {
			t.Errorf("LoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestRequireLoopbackRefusesOtherHosts(t *testing.T) {
	reached := 0
	h := RequireLoopback(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	for host, want := range map[string]int{
		"127.0.0.1:9": http.StatusOK,
		"rebind.test": http.StatusForbidden,
		"192.168.1.4": http.StatusForbidden,
	} {
		before := reached
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %q: status %d, want %d", host, rec.Code, want)
		}
		if (reached > before) != (want == http.StatusOK) {
			t.Errorf("Host %q: next handler reached=%v", host, reached > before)
		}
	}
}
