//go:build js && wasm

package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net"
	"sync"
	"syscall/js"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/secure"
)

func main() {
	api := js.Global().Get("Object").New()
	set := func(name string, f func(args []js.Value) any) { api.Set(name, js.FuncOf(guard(f))) }
	set("newSeed", func([]js.Value) any { return toJS(secure.NewSeed()) })
	set("publicKeys", func(a []js.Value) any {
		id := identity(a[0], a[1], js.Undefined())
		return keysToJS(id.Public())
	})
	set("fingerprint", func(a []js.Value) any {
		f := keys(a[0]).Fingerprint()
		return toJS(f[:])
	})
	set("safetyCode", func(a []js.Value) any {
		var out []any
		for _, g := range secure.SafetyCode(keys(a[0]), keys(a[1])) {
			out = append(out, g)
		}
		return out
	})
	set("grantMessage", func(a []js.Value) any {
		o := a[0]
		g := secure.Grant{Method: o.Get("method").String(), Role: o.Get("role").String(), Nonce: fromJS(o.Get("nonce"))}
		g.Host, g.Device = fingerprint(o.Get("host")), fingerprint(o.Get("device"))
		if t := o.Get("target"); t.Truthy() {
			g.Target = fromJS(t)
		}
		return toJS(g.Message())
	})
	set("signGrant", func(a []js.Value) any {
		sig, err := secure.SignGrant(fromJS(a[0]), fromJS(a[1]))
		if err != nil {
			panic(err)
		}
		return toJS(sig)
	})
	set("backoff", func([]js.Value) any {
		var b secure.Backoff
		return map[string]any{
			"delay": js.FuncOf(func(js.Value, []js.Value) any { return b.Delay().Milliseconds() }),
			"ended": js.FuncOf(func(_ js.Value, a []js.Value) any {
				b.Ended(time.Duration(a[0].Int()) * time.Millisecond)
				return nil
			}),
			"restarting": js.FuncOf(func(js.Value, []js.Value) any {
				b.Restarting()
				return nil
			}),
		}
	})
	set("dial", func(a []js.Value) any {
		o := a[0]
		host := keys(o.Get("host"))
		return open(o, func(ctx context.Context, raw net.Conn, id *secure.Identity) (*secure.Conn, string, error) {
			c, role, err := secure.Dial(ctx, raw, id, host, secure.Timing{})
			return c, string(role), err
		})
	})
	set("dialPair", func(a []js.Value) any {
		o := a[0]
		link := fingerprint(o.Get("fingerprint"))
		return open(o, func(ctx context.Context, raw net.Conn, id *secure.Identity) (*secure.Conn, string, error) {
			c, err := secure.DialPair(ctx, raw, id, link, secure.Timing{})
			return c, "", err
		})
	})
	set("dialEmailPair", func(a []js.Value) any {
		return open(a[0], func(ctx context.Context, raw net.Conn, id *secure.Identity) (*secure.Conn, string, error) {
			c, err := secure.DialEmailPair(ctx, raw, id, secure.Timing{})
			return c, "", err
		})
	})
	js.Global().Set("flockdeckSecure", api)
	if ready := js.Global().Get("flockdeckSecureReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}
	select {}
}

// guard turns a panic, from a bad argument, into a returned Error rather than
// the end of the program.
func guard(f func([]js.Value) any) func(js.Value, []js.Value) any {
	return func(_ js.Value, args []js.Value) (out any) {
		defer func() {
			if p := recover(); p != nil {
				out = jsError("protocol", errors.New("bad argument"))
			}
		}()
		return f(args)
	}
}

func toJS(b []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}

func fromJS(v js.Value) []byte {
	b := make([]byte, v.Get("byteLength").Int())
	js.CopyBytesToGo(b, v)
	return b
}

func keys(v js.Value) secure.PublicKeys {
	return secure.PublicKeys{MLDSA: fromJS(v.Get("mldsa")), Ed25519: fromJS(v.Get("ed25519"))}
}

func keysToJS(k secure.PublicKeys) any {
	f := k.Fingerprint()
	return map[string]any{"mldsa": toJS(k.MLDSA), "ed25519": toJS(k.Ed25519), "fingerprint": toJS(f[:])}
}

func fingerprint(v js.Value) (f secure.Fingerprint) {
	b := fromJS(v)
	if len(b) != len(f) {
		panic("bad fingerprint")
	}
	copy(f[:], b)
	return f
}

type webSigner struct {
	public ed25519.PublicKey
	sign   js.Value
}

func (s webSigner) Public() ed25519.PublicKey { return s.public }

func (s webSigner) SignBinding(message []byte) ([]byte, error) {
	v, err := await(js.Global().Get("Promise").Call("resolve", s.sign.Invoke(toJS(message))))
	if err != nil {
		return nil, err
	}
	// WebCrypto gives an ArrayBuffer.
	return fromJS(js.Global().Get("Uint8Array").New(v)), nil
}

func identity(seed, public, sign js.Value) *secure.Identity {
	id, err := secure.NewIdentity(fromJS(seed), webSigner{fromJS(public), sign})
	if err != nil {
		panic(err)
	}
	return id
}

// await waits for a promise. It must not run on a callback from JavaScript.
func await(promise js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	ch := make(chan result, 1)
	ok := js.FuncOf(func(_ js.Value, a []js.Value) any { ch <- result{v: a[0]}; return nil })
	defer ok.Release()
	bad := js.FuncOf(func(js.Value, []js.Value) any { ch <- result{err: errors.New("the signature failed")}; return nil })
	defer bad.Release()
	promise.Call("then", ok, bad)
	r := <-ch
	return r.v, r.err
}

func jsError(code string, err error) js.Value {
	e := js.Global().Get("Error").New(err.Error())
	e.Set("code", code)
	return e
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, secure.ErrHostKey):
		return "host_key"
	case errors.Is(err, secure.ErrVersion):
		return "version"
	case errors.Is(err, secure.ErrPending):
		return "pending"
	case errors.Is(err, secure.ErrRefused):
		return "refused"
	case errors.Is(err, context.Canceled):
		return "aborted"
	}
	return "protocol"
}

// promise runs f on its own goroutine.
func promise(f func() (any, error)) js.Value {
	var run js.Func
	run = js.FuncOf(func(_ js.Value, a []js.Value) any {
		resolve, reject := a[0], a[1]
		go func() {
			v, err := f()
			if err != nil {
				reject.Invoke(jsError(errorCode(err), err))
				return
			}
			resolve.Invoke(v)
		}()
		return nil
	})
	p := js.Global().Get("Promise").New(run)
	run.Release() // the executor has already run
	return p
}

func open(o js.Value, dial func(context.Context, net.Conn, *secure.Identity) (*secure.Conn, string, error)) any {
	id := identity(o.Get("seed"), o.Get("ed25519Public"), o.Get("sign"))
	raw := &tunnel{send: o.Get("send"), shut: o.Get("close"), more: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	fn, drop := register(map[string]func([]js.Value) any{
		"push": func(a []js.Value) any { raw.push(fromJS(a[0]), nil); return nil },
		"end":  func([]js.Value) any { raw.push(nil, io.EOF); return nil },
		"abort": func([]js.Value) any {
			cancel()
			raw.Close()
			return nil
		},
	})
	return map[string]any{
		"push":  fn("push"),
		"end":   fn("end"),
		"abort": fn("abort"),
		"channel": promise(func() (any, error) {
			c, role, err := dial(ctx, raw, id)
			if err != nil {
				cancel()
				drop()
				return nil, err
			}
			go func() {
				<-c.Done()
				cancel()
				drop()
			}()
			return channel(c, role), nil
		}),
	}
}

func channel(c *secure.Conn, role string) any {
	var reading sync.Mutex
	ctx := context.Background()
	fn, drop := register(map[string]func([]js.Value) any{
		"read": func([]js.Value) any {
			return promise(func() (any, error) {
				reading.Lock()
				defer reading.Unlock()
				b, err := c.Read(ctx)
				if err != nil {
					return nil, err
				}
				return toJS(b), nil
			})
		},
		// Written before it returns, so that messages keep their order.
		"write": func(a []js.Value) any {
			err := c.Write(ctx, fromJS(a[0]))
			if err != nil {
				return js.Global().Get("Promise").Call("reject", jsError(errorCode(err), err))
			}
			return js.Global().Get("Promise").Call("resolve")
		},
		"close": func([]js.Value) any { c.Close(); return nil },
	})
	go func() {
		<-c.Done()
		drop()
	}()
	return map[string]any{
		"role":    role,
		"host":    keysToJS(c.Peer()),
		"read":    fn("read"),
		"write":   fn("write"),
		"close":   fn("close"),
		"replace": when(c.Replace()),
		"closed":  when(c.Done()),
	}
}

// A connection's functions are not made with js.FuncOf each, which would
// keep the connection for the life of the page unless released, and a
// released function answers undefined where the page expects a promise.
// They are bound with Function.prototype.bind to one shared function, which
// finds what to do by the connection's number. Once the connection has
// ended its entry goes, and the page may go on calling: a read or a write is
// refused, anything else does nothing.
var (
	handlesMu  sync.Mutex
	handles    = map[int]map[string]func([]js.Value) any{}
	nextHandle int
	shared     = js.FuncOf(guard(func(a []js.Value) any {
		handlesMu.Lock()
		f := handles[a[0].Int()][a[1].String()]
		handlesMu.Unlock()
		if f != nil {
			return f(a[2:])
		}
		if name := a[1].String(); name == "read" || name == "write" {
			return js.Global().Get("Promise").Call("reject", jsError("protocol", errors.New("the connection has ended")))
		}
		return nil
	}))
)

// register keeps fns under a new number. fn is the page's function for one of
// them; drop forgets them all.
func register(fns map[string]func([]js.Value) any) (fn func(name string) js.Value, drop func()) {
	handlesMu.Lock()
	nextHandle++
	n := nextHandle
	handles[n] = fns
	handlesMu.Unlock()
	fn = func(name string) js.Value { return shared.Call("bind", js.Null(), n, name) }
	drop = func() {
		handlesMu.Lock()
		delete(handles, n)
		handlesMu.Unlock()
	}
	return fn, drop
}

func when(ch <-chan struct{}) js.Value {
	return promise(func() (any, error) { <-ch; return nil, nil })
}

// tunnel is the byte stream inside the relay's WebSocket, as a net.Conn.
type tunnel struct {
	send, shut js.Value
	more       chan struct{}

	mu   sync.Mutex
	buf  []byte
	err  error
	once sync.Once
}

// maxMessage is the largest message of section 8.5; maxHeld bounds what waits
// to be read.
const (
	maxMessage = 64 << 10
	maxHeld    = 8 << 20
)

// push never blocks: it is called from JavaScript.
func (t *tunnel) push(b []byte, err error) {
	t.mu.Lock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > maxHeld {
		t.buf, err = nil, errors.New("too much unread")
	}
	if t.err == nil {
		t.err = err
	}
	t.mu.Unlock()
	select {
	case t.more <- struct{}{}:
	default:
	}
}

func (t *tunnel) Read(p []byte) (int, error) {
	for {
		t.mu.Lock()
		if len(t.buf) > 0 {
			n := copy(p, t.buf)
			t.buf = t.buf[n:]
			t.mu.Unlock()
			return n, nil
		}
		err := t.err
		t.mu.Unlock()
		if err != nil {
			t.push(nil, nil) // wake any other reader
			return 0, err
		}
		<-t.more
	}
}

func (t *tunnel) Write(p []byte) (n int, err error) {
	t.mu.Lock()
	closed := t.err == net.ErrClosed
	t.mu.Unlock()
	if closed {
		return 0, net.ErrClosed
	}
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("the tunnel refused the bytes")
		}
	}()
	for n < len(p) {
		chunk := p[n:min(n+maxMessage, len(p))]
		t.send.Invoke(toJS(chunk))
		n += len(chunk)
	}
	return n, nil
}

func (t *tunnel) Close() error {
	t.once.Do(func() {
		t.mu.Lock()
		t.buf, t.err = nil, net.ErrClosed
		t.mu.Unlock()
		select {
		case t.more <- struct{}{}:
		default:
		}
		defer func() { recover() }()
		t.shut.Invoke()
	})
	return nil
}

type addr struct{}

func (addr) Network() string { return "tunnel" }
func (addr) String() string  { return "tunnel" }

func (t *tunnel) LocalAddr() net.Addr              { return addr{} }
func (t *tunnel) RemoteAddr() net.Addr             { return addr{} }
func (t *tunnel) SetDeadline(time.Time) error      { return nil }
func (t *tunnel) SetReadDeadline(time.Time) error  { return nil }
func (t *tunnel) SetWriteDeadline(time.Time) error { return nil }
