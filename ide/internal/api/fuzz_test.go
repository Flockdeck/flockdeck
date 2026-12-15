package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strconv"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// script is a Transport that reads its messages in turn, then ends, and
// broadcasts an event as it hands over each one, so that events.want's
// holding and releasing run between requests.
type script struct {
	s    *Server
	msgs [][]byte
}

func (p *script) Read(context.Context) ([]byte, error) {
	if len(p.msgs) == 0 {
		return nil, io.EOF
	}
	b := p.msgs[0]
	p.msgs = p.msgs[1:]
	p.s.Broadcast("files.changed", proto.Empty{})
	return b, nil
}

func (p *script) Write(context.Context, []byte) error { return nil }
func (p *script) Close() error                        { return nil }

// FuzzRequests feeds a device's control requests, one per line, through a
// whole connection: hello and events.want first, as a phone sends them, then
// whatever else. The connection must end once its input does.
func FuzzRequests(f *testing.F) {
	f.Add([]byte(`{"id":1,"method":"hello","params":{"major":` + strconv.Itoa(proto.Major) + `}}` + "\n" +
		`{"id":2,"method":"events.want","params":{"events":["session.changed","files.changed"]}}` + "\n" +
		`{"id":3,"method":"events.want","params":{"events":[]}}`))
	f.Add([]byte(`{"id":1,"method":"events.want","params":{"events":null}}` + "\n" + `{"id":2,"method":"hello","params":"x"}`))
	f.Fuzz(func(t *testing.T, input []byte) {
		s := New(Options{})
		p := &script{s: s}
		for _, line := range bytes.Split(input, []byte("\n")) {
			b, err := proto.Frame{Type: proto.FrameControl, Payload: line}.Encode()
			if err != nil {
				return
			}
			p.msgs = append(p.msgs, b)
		}
		served := make(chan struct{})
		go func() { defer close(served); _ = s.ServeConn(context.Background(), p, proto.RoleWatch) }()
		select {
		case <-served:
		case <-time.After(10 * time.Second):
			t.Fatal("the connection did not end with its input")
		}
	})
}

// FuzzFrames feeds raw frames, one per line, through a whole connection that
// has said hello and has a method that opens a stream, echoing what it reads,
// so that data, window, close and reset frames reach a live stream. The
// connection must end once its input does.
func FuzzFrames(f *testing.F) {
	hello, _ := json.Marshal(proto.Request{ID: 1, Method: "hello", Params: json.RawMessage(`{"major":` + strconv.Itoa(proto.Major) + `}`)})
	open, _ := json.Marshal(proto.Request{ID: 2, Method: "files.read", Params: json.RawMessage("{}")})
	frame := func(fr proto.Frame) []byte {
		b, err := fr.Encode()
		if err != nil {
			f.Fatal(err)
		}
		return b
	}
	f.Add(bytes.Join([][]byte{
		frame(proto.Frame{Type: proto.FrameData, Stream: 1, Payload: []byte("abc")}),
		frame(proto.Window(1, 3)),
		frame(proto.Frame{Type: proto.FrameClose, Stream: 1}),
	}, []byte("\n")))
	f.Add(frame(proto.Frame{Type: proto.FrameReset, Stream: 1, Payload: []byte("x")}))
	f.Add([]byte{0, 0, 0})
	f.Fuzz(func(t *testing.T, input []byte) {
		s := New(Options{})
		s.Handle("files.read", Func(func(ctx context.Context, c *Conn, _ proto.Empty) (proto.StreamResult, error) {
			id, err := c.Stream(ctx, func(st *Stream) error {
				_, err := io.Copy(st, st)
				return err
			})
			return proto.StreamResult{Stream: id}, err
		}))
		p := &script{s: s, msgs: [][]byte{
			frame(proto.Frame{Type: proto.FrameControl, Payload: hello}),
			frame(proto.Frame{Type: proto.FrameControl, Payload: open}),
		}}
		p.msgs = append(p.msgs, bytes.Split(input, []byte("\n"))...)
		served := make(chan struct{})
		go func() { defer close(served); _ = s.ServeConn(context.Background(), p, proto.RoleOwner) }()
		select {
		case <-served:
		case <-time.After(10 * time.Second):
			t.Fatal("the connection did not end with its input")
		}
	})
}
