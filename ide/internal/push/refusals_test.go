package push

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
)

// connectAs opens a connection whose context is base and returns a function
// that calls a method on it.
func connectAs(t *testing.T, srv *api.Server, base context.Context, role proto.Role) func(method string, params any) *proto.Error {
	t.Helper()
	c := apitest.Connect(t, srv, base, role)
	return func(method string, params any) *proto.Error { return c.Call(method, params, nil) }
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

// pairedAs is the context of a tunnel connection from a paired device, marked by
// the device list itself so that no test-only way to claim a caller is needed.
func pairedAs(t *testing.T, id string, role proto.Role) context.Context {
	t.Helper()
	key := []byte("key of " + id)
	list, err := json.Marshal(map[string]any{"devices": []map[string]any{
		{"id": id, "role": role, "mldsa": key, "verifiedAt": time.Now()},
	}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "devices.json"), list, 0o600); err != nil {
		t.Fatal(err)
	}
	store := trust.Open(trust.Options{Dir: dir})
	t.Cleanup(store.Close)
	return store.Context(context.Background(), secure.PublicKeys{MLDSA: key})
}

// A watch device changes and tests its own notifications and nobody else's.
func TestAWatchDeviceMayNotTouchAnothers(t *testing.T) {
	s, relay, devices, _ := service(proto.PushKinds{Waiting: true})
	devices.subs["tablet"] = trust.PushSub{Endpoint: endpoint}
	srv := api.New(api.Options{})
	Register(srv, s)
	tablet := connectAs(t, srv, pairedAs(t, "tablet", proto.RoleWatch), proto.RoleWatch)

	if e := tablet("push.set", proto.PushSetParams{ID: "phone"}); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("push.set on another device: %v", e)
	}
	if e := tablet("push.test", proto.IDParams{ID: "phone"}); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("push.test on another device: %v", e)
	}
	if !devices.subs["phone"].Kinds.Waiting {
		t.Error("the phone's notifications changed")
	}
	s.Wait()
	if relay.count() != 0 {
		t.Errorf("%d pushes sent", relay.count())
	}
	// The same call about itself is allowed, so the caller above was the tablet.
	if e := tablet("push.set", proto.PushSetParams{ID: "tablet"}); e != nil {
		t.Errorf("push.set on itself: %v", e)
	}
}
