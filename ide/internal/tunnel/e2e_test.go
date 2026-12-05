package tunnel

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

// relayEnv names a built flockdeck-relay, which is in a private repository. The
// test is skipped without it.
const relayEnv = "FLOCKDECK_TEST_RELAY_BIN"

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// tap forwards to the relay and keeps everything the relay sends. A server's
// WebSocket frames are not masked, so that is every byte it copies, readable.
func tap(t *testing.T, to string) (addr string, sent func() []byte) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var seen bytes.Buffer
	record := writerFunc(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return seen.Write(b)
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", to)
			if err != nil {
				c.Close()
				continue
			}
			go func() { _, _ = io.Copy(s, c); s.Close() }()
			go func() { _, _ = io.Copy(io.MultiWriter(c, record), s); c.Close() }()
		}
	}()
	return l.Addr().String(), func() []byte {
		mu.Lock()
		defer mu.Unlock()
		return bytes.Clone(seen.Bytes())
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// join is a device's socket at the relay, as one stream once it says ready.
func join(t *testing.T, base, path, first string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, base+"/api/ide/v1/"+path, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { ws.CloseNow() })
	if err := ws.Write(ctx, websocket.MessageText, []byte(first)); err != nil {
		return nil, err
	}
	if _, _, err := ws.Read(ctx); err != nil {
		return nil, err
	}
	return websocket.NetConn(context.Background(), ws, websocket.MessageBinary), nil
}

func TestAgainstTheRelay(t *testing.T) {
	bin := os.Getenv(relayEnv)
	if bin == "" {
		t.Skip(relayEnv + " is not set")
	}
	addr := freeAddr(t)
	public, sent := tap(t, addr)
	data := t.TempDir()
	start := func() (stop func()) {
		cmd := exec.Command(bin, "serve", "-addr", addr, "-public-url", "http://"+public, "-data", data,
			"-admin-addr", "", "-ide-client-origin", "http://client.localhost")
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stop = sync.OnceFunc(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		t.Cleanup(stop)
		eventually(t, "the relay", func() bool {
			resp, err := http.Get("http://" + addr + "/healthz")
			if err != nil {
				return false
			}
			resp.Body.Close()
			return true
		})
		return stop
	}
	stop := start()

	f := newFixture(t, nil)
	cfg := f.cfg
	cfg.StateDir = t.TempDir()
	expires := time.Now().Add(time.Minute)
	paired := make(chan struct{}, 1)
	cfg.Pairing = func() (time.Time, bool) { return expires, true }
	cfg.Pair = func(context.Context, *secure.Conn) { paired <- struct{}{} }
	r := NewRemote(cfg, "build-01")
	t.Cleanup(r.Close)
	ctx := context.Background()
	base := "http://" + public
	if _, err := r.Enable(ctx, EnableOptions{Relay: base}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "connected", func() bool { return r.Status().Connected })
	hostID, err := secure.LoadHostIdentity(cfg.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	f.hostID = hostID

	// Pairing, through the rendezvous.
	secret := "AAAAAAAAAAAAAAAAAAAAAA" // 16 zero bytes
	if err := r.OpenRendezvous(ctx, hashOf(string(make([]byte, 16))), time.Minute); err != nil {
		t.Fatal(err)
	}
	raw, err := join(t, base, "pair", `{"rendezvous":"`+secret+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pc, err := secure.DialPair(pctx, raw, newIdentity(t), hostID.Fingerprint(), secure.Timing{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	select {
	case <-paired:
	case <-pctx.Done():
		t.Fatal("Pair was not called")
	}

	// A paired device, through its route.
	token := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" // 32 zero bytes
	f.mu.Lock()
	f.routes = []Route{{ID: "r1", Hash: hashOf(string(make([]byte, 32)))}}
	f.mu.Unlock()
	if err := r.SetRoutes(ctx, f.cfg.Routes()); err != nil {
		t.Fatal(err)
	}
	owner := f.pair(proto.RoleOwner)
	use := func() *client {
		var raw net.Conn
		eventually(t, "the route", func() bool {
			raw, err = join(t, base, "connect", `{"routeId":"r1","token":"`+token+`"}`)
			return err == nil
		})
		c, _, err := f.dial(raw, owner)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		cl := &client{t: t, c: c}
		if resp := cl.call("hello", proto.HelloParams{Major: proto.Major}); resp.Error != nil {
			t.Fatal(resp.Error)
		}
		// Far over one relay message.
		if resp := cl.call("projects.list", map[string]string{"x": string(bytes.Repeat([]byte("plainly-secret "), 40000))}); resp.Error != nil {
			t.Fatal(resp.Error)
		}
		return cl
	}
	use()

	// A restarted relay has nothing until the host connects and sends it again.
	stop()
	eventually(t, "the drop", func() bool { return !r.Status().Connected })
	start()
	eventually(t, "the host back", func() bool { return r.Status().Connected })
	c := use()
	f.list.revoke(owner)
	if _, err := c.read(); err == nil {
		t.Fatal("a revoked device is still connected")
	}

	for _, plain := range []string{"plainly-secret", "projects.list", "build-01"} {
		if bytes.Contains(sent(), []byte(plain)) {
			t.Errorf("the relay sent %q in clear", plain)
		}
	}
	if err := r.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := join(t, base, "connect", `{"routeId":"r1","token":"`+token+`"}`); websocket.CloseStatus(err) != 4001 {
		t.Fatal("the route is still there:", err)
	}
}
