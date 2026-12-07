package term

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"runtime"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

type pipe struct{ in, out chan []byte }

func (p pipe) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-p.in:
		return b, nil
	case <-ctx.Done():
		return nil, io.EOF
	}
}

func (p pipe) Write(ctx context.Context, b []byte) error {
	select {
	case p.out <- b:
		return nil
	case <-ctx.Done():
		return io.EOF
	}
}

func (p pipe) Close() error { return nil }

func TestMethodsOverAConnection(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	dir := t.TempDir()
	srv := api.New(api.Options{})
	Register(srv, m, func(proto.CheckoutParams) (string, error) { return dir, nil })
	p := pipe{make(chan []byte), make(chan []byte, 1024)}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go srv.ServeConn(ctx, p, proto.RoleOwner)

	var stream uint32
	var output bytes.Buffer
	var id uint64
	closed := false
	next := func() proto.Frame {
		select {
		case b := <-p.out:
			f, err := proto.Decode(b)
			if err != nil {
				t.Fatal(err)
			}
			if f.Type == proto.FrameData && f.Stream == stream {
				output.Write(f.Payload)
			}
			if f.Type == proto.FrameClose && f.Stream == stream {
				closed = true // may arrive before term.close is answered
			}
			return f
		case <-ctx.Done():
			t.Fatalf("timed out; output %q", output.String())
			return proto.Frame{}
		}
	}
	call := func(method string, params, result any) {
		id++
		raw, _ := json.Marshal(params)
		req, _ := json.Marshal(proto.Request{ID: id, Method: method, Params: raw})
		b, _ := proto.Frame{Type: proto.FrameControl, Payload: req}.Encode()
		p.in <- b
		for {
			f := next()
			var res proto.Response
			if f.Type != proto.FrameControl || json.Unmarshal(f.Payload, &res) != nil || res.ID != id {
				continue
			}
			if res.Error != nil {
				t.Fatalf("%s: %v", method, res.Error)
			}
			if result != nil {
				if err := json.Unmarshal(res.Result, result); err != nil {
					t.Fatal(err)
				}
			}
			return
		}
	}
	call("hello", proto.HelloParams{Major: proto.Major}, nil)
	var term proto.Terminal
	// A terminal nobody opened as a shell, as a session's is, is not listed.
	other, err := m.Start(Spec{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	project := proto.ProjectParams{ProjectID: "p1"}
	call("term.open", proto.TermOpenParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p1"}, Cols: 90, Rows: 20}, &term)
	var list proto.TermList
	call("term.list", project, &list)
	if len(list.Terminals) != 1 || list.Terminals[0].ID != term.ID {
		t.Fatalf("term.list = %+v, want only %s", list.Terminals, term.ID)
	}
	var att proto.TermAttachResult
	call("term.attach", proto.IDParams{ID: term.ID}, &att)
	stream = att.Stream
	call("term.resize", proto.TermResizeParams{ID: term.ID, Cols: 100, Rows: 30}, nil)
	line := "echo got-$((6*7))\r"
	if runtime.GOOS == "windows" {
		line = "echo got-$(6*7)\r" // PowerShell
		if tm, _ := m.Get(term.ID); tm.title == "cmd" {
			line = "set /a 6*7*1000\r"
		}
	}
	call("term.input", proto.TermInputParams{ID: term.ID, Data: line}, nil)
	for !bytes.Contains(output.Bytes(), []byte("got-42")) && !bytes.Contains(output.Bytes(), []byte("42000")) {
		next()
	}
	call("term.close", proto.IDParams{ID: term.ID}, nil)
	for !closed {
		next()
	}
	list = proto.TermList{}
	call("term.list", project, &list)
	if len(list.Terminals) != 0 {
		t.Fatalf("term.list after close = %+v", list.Terminals)
	}
}

func TestReplayLenCountsWhatAReaderStartsWith(t *testing.T) {
	r := ring{buf: make([]byte, 8)}
	for _, p := range []string{"abc", "defg", "hij", "klmnopqrst"} {
		r.write([]byte(p))
		if r.len() != len(r.bytes()) {
			t.Fatalf("after %q: len %d, bytes %d", p, r.len(), len(r.bytes()))
		}
	}
}

// The sign-in terminal has no project and prints the login URL.
func TestShellWithNoProjectIsOwnersOnly(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	srv := api.New(api.Options{})
	Register(srv, m, func(proto.CheckoutParams) (string, error) { return t.TempDir(), nil })
	shell, err := m.Start(Spec{Dir: t.TempDir(), Project: noProject})
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []proto.Role{proto.RoleWatch, proto.RoleOwner} {
		p := pipe{make(chan []byte), make(chan []byte, 1024)}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		go srv.ServeConn(ctx, p, role)
		var id uint64
		call := func(method string, params any) proto.Response {
			id++
			raw, _ := json.Marshal(params)
			req, _ := json.Marshal(proto.Request{ID: id, Method: method, Params: raw})
			b, _ := proto.Frame{Type: proto.FrameControl, Payload: req}.Encode()
			p.in <- b
			for {
				select {
				case b := <-p.out:
					f, err := proto.Decode(b)
					if err != nil {
						t.Fatal(err)
					}
					var res proto.Response
					if f.Type == proto.FrameControl && json.Unmarshal(f.Payload, &res) == nil && res.ID == id {
						return res
					}
				case <-ctx.Done():
					t.Fatal("timed out")
				}
			}
		}
		call("hello", proto.HelloParams{Major: proto.Major})
		owner := role == proto.RoleOwner
		// "~" is how the host marks them, and no way round.
		for _, project := range []string{"", noProject} {
			var list proto.TermList
			res := call("term.list", proto.ProjectParams{ProjectID: project})
			if err := json.Unmarshal(res.Result, &list); err != nil {
				t.Fatalf("%s: term.list: %v %v", role, res.Error, err)
			}
			if got := len(list.Terminals) == 1; got != owner {
				t.Errorf("%s: term.list %q = %+v", role, project, list.Terminals)
			}
		}
		res := call("term.attach", proto.IDParams{ID: shell.Info().ID})
		if owner && res.Error != nil || !owner && (res.Error == nil || res.Error.Code != proto.CodeForbidden) {
			t.Errorf("%s: term.attach error = %v", role, res.Error)
		}
	}
}
