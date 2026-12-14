package provider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
)

type projectDefaults map[string]string

func (p projectDefaults) SetProvider(id, provider string) (proto.Project, error) {
	p[id] = provider
	return proto.Project{ID: id, Provider: provider}, nil
}

// Changes reach the audit log by name alone, and a project's default is only
// a provider there is, with Anthropic kept as none.
func TestTheProvidersMethods(t *testing.T) {
	s := open(t, t.TempDir())
	srv := api.New(api.Options{})
	var audit []string
	defaults := projectDefaults{}
	provider.Register(srv, s, defaults, func(_ context.Context, action, target string) { audit = append(audit, action+" "+target) })
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)

	var list proto.ProviderList
	if e := c.Call("providers.set", proto.ProviderSetParams{Provider: service("https://example.test"), Token: secret}, &list); e != nil || len(list.Providers) != 2 {
		t.Fatalf("set: %v %v", e, list)
	}
	id := list.Providers[1].ID
	if e := c.Call("settings.setProvider", proto.ProviderParams{ProjectID: "p", Provider: "gone"}, nil); e == nil || defaults["p"] != "" {
		t.Errorf("a project's default was set to a provider there is not: %v", e)
	}
	if e := c.Call("settings.setProvider", proto.ProviderParams{ProjectID: "p", Provider: id}, nil); e != nil || defaults["p"] != id {
		t.Errorf("set default: %v %v", e, defaults)
	}
	if e := c.Call("settings.setProvider", proto.ProviderParams{ProjectID: "p", Provider: provider.DefaultID}, nil); e != nil || defaults["p"] != "" {
		t.Errorf("back to Anthropic: %v %v", e, defaults)
	}
	var st proto.ProviderStatus
	if e := c.Call("providers.status", proto.IDParams{ID: id}, &st); e != nil || st.ID != id || st.State != "" {
		t.Errorf("status of a service: %v %+v", e, st)
	}
	if e := c.Call("providers.pull", proto.IDParams{ID: id}, nil); e == nil {
		t.Error("pulled a service's model")
	}
	if e := c.Call("providers.set", proto.ProviderSetParams{Provider: proto.Provider{Name: "Local", Kind: proto.ProviderOllama, Model: "qwen"}}, &list); e != nil {
		t.Fatalf("set local: %v", e)
	}
	local := list.Providers[2].ID
	if e := c.Call("providers.pull", proto.IDParams{ID: local}, nil); e != nil {
		t.Errorf("pull: %v", e)
	}
	if e := c.Call("providers.status", proto.IDParams{ID: local}, &st); e != nil || st.State != proto.ProviderReady {
		t.Errorf("status after the pull: %v %+v", e, st)
	}
	if e := c.Call("providers.remove", proto.IDParams{ID: id}, &list); e != nil || len(list.Providers) != 2 {
		t.Fatalf("remove: %v %v", e, list)
	}
	if got := strings.Join(audit, ", "); got != "provider_set Service, provider_set Local, provider_pull Local, provider_remove Service" {
		t.Errorf("audit: %s", got)
	}
}
