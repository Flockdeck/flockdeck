package term

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestShellWithNoProject(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	srv := api.New(api.Options{})
	Register(srv, m, func(proto.CheckoutParams) (string, error) { return "", errors.New("no such project") })
	p := pipe{make(chan []byte), make(chan []byte, 1024)}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go srv.ServeConn(ctx, p, proto.RoleOwner)

	var id uint64
	call := func(method string, params, result any) {
		t.Helper()
		id++
		raw, _ := json.Marshal(params)
		body, _ := json.Marshal(proto.Request{ID: id, Method: method, Params: raw})
		frame, err := proto.Frame{Type: proto.FrameControl, Payload: body}.Encode()
		if err != nil {
			t.Fatal(err)
		}
		p.in <- frame
		for {
			f, err := proto.Decode(<-p.out)
			if err != nil {
				t.Fatal(err)
			}
			var res proto.Response
			if f.Type != proto.FrameControl || json.Unmarshal(f.Payload, &res) != nil || res.ID != id {
				continue
			}
			if res.Error != nil {
				t.Fatal(method, res.Error)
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
	var opened proto.Terminal
	call("term.open", proto.TermOpenParams{Cols: 80, Rows: 8}, &opened)
	var list proto.TermList
	call("term.list", proto.ProjectParams{}, &list)
	if len(list.Terminals) != 1 || list.Terminals[0].ID != opened.ID {
		t.Fatalf("%+v", list)
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatal(err)
	}
}
