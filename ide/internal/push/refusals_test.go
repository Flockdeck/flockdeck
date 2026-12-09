package push

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
)

// connectAs opens a connection whose context is base and returns a function
// that calls a method on it.
func connectAs(t *testing.T, srv *api.Server, base context.Context, role proto.Role) func(method string, params any) *proto.Error {
	t.Helper()
	p := pipe{make(chan []byte), make(chan []byte, 64)}
	ctx, cancel := context.WithTimeout(base, 30*time.Second)
	t.Cleanup(cancel)
	go srv.ServeConn(ctx, p, role)
	var id uint64
	call := func(method string, params any) *proto.Error {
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
					return res.Error
				}
			case <-ctx.Done():
				t.Fatal("timed out")
			}
		}
	}
	if err := call("hello", proto.HelloParams{Major: proto.Major}); err != nil {
		t.Fatal(err)
	}
	return call
}

// A connection with no device, even an Owner one, may not use any push method.
// The machine itself may read and change settings but is not a browser, so it
// cannot subscribe.
func TestPushMethodsNeedADevice(t *testing.T) {
	s, relay, devices, _ := service(proto.PushKinds{Waiting: true})
	srv := api.New(api.Options{})
	Register(srv, s)
	anon := connectAs(t, srv, context.Background(), proto.RoleOwner)
	shell := connectAs(t, srv, trust.Local(context.Background()), proto.RoleOwner)

	for _, m := range proto.Methods {
		if !strings.HasPrefix(m.Name, "push.") {
			continue
		}
		var params any
		switch m.Name {
		case "push.subscribe":
			params = proto.PushSubscribeParams{Endpoint: endpoint}
		case "push.set":
			params = proto.PushSetParams{ID: "phone"}
		case "push.test":
			params = proto.IDParams{ID: "phone"}
		}
		if e := anon(m.Name, params); e == nil || e.Code != proto.CodeForbidden {
			t.Errorf("%s without a device: %v", m.Name, e)
		}
	}
	for _, m := range []string{"push.subscribe", "push.unsubscribe"} {
		if e := shell(m, proto.PushSubscribeParams{Endpoint: endpoint}); e == nil || e.Code != proto.CodeForbidden {
			t.Errorf("%s by the machine: %v", m, e)
		}
	}
	if len(devices.subs) != 1 || devices.subs["phone"].Endpoint != endpoint {
		t.Errorf("subscriptions changed: %v", devices.subs)
	}
	s.Wait()
	if relay.count() != 0 {
		t.Errorf("%d pushes sent", relay.count())
	}
	// The machine may ask about a device that does not take push, and gets not found.
	if e := shell("push.set", proto.PushSetParams{ID: "nobody"}); e == nil || e.Code != proto.CodeNotFound {
		t.Errorf("unknown device: %v", e)
	}
}
