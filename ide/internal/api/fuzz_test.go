package api

import (
	"bytes"
	"context"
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
