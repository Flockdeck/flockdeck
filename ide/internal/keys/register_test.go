package keys

import (
	"context"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A key is set only for an open project, can be removed after its project
// closed, and reaches the audit log by name alone.
func TestTheKeysMethods(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Options{})
	var audit []string
	open := map[string]bool{"p1": true}
	Register(srv, s, func(id string) error {
		if !open[id] {
			return api.Errorf(proto.CodeNotFound, "that project is not open")
		}
		return nil
	}, func(_ context.Context, action, target string) { audit = append(audit, action+" "+target) })
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)

	if e := c.Call("keys.set", proto.KeySetParams{Name: "ANTHROPIC_API_KEY", ProjectID: "p2", Value: secret}, nil); e == nil || e.Code != proto.CodeNotFound {
		t.Fatalf("a key was set for a project that is not open: %v", e)
	}
	var list proto.KeyList
	if e := c.Call("keys.set", proto.KeySetParams{Name: "ANTHROPIC_API_KEY", ProjectID: "p1", Value: secret}, &list); e != nil || len(list.Keys) != 1 {
		t.Fatalf("set: %v %v", e, list)
	}
	open["p1"] = false
	if e := c.Call("keys.remove", proto.KeyParams{Name: "ANTHROPIC_API_KEY", ProjectID: "p1"}, &list); e != nil || len(list.Keys) != 0 {
		t.Fatalf("a closed project's key was not removed: %v %v", e, list)
	}
	if got := strings.Join(audit, ", "); got != "key_set ANTHROPIC_API_KEY, key_remove ANTHROPIC_API_KEY" {
		t.Errorf("audit: %s", got)
	}
}
