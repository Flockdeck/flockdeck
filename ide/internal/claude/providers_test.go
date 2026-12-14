package claude

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The layers go host, project keys, provider, Flockdeck's own, each replacing
// the one before; a session on another provider loses Anthropic's sign-in
// wherever it was set, on Windows whatever its case.
func TestLaunchEnvLayersAndSignsOutOfAnthropic(t *testing.T) {
	host := []string{"ANTHROPIC_API_KEY=host", "CLAUDE_CODE_OAUTH_TOKEN=o", "ANTHROPIC_BASE_URL=host", "PATH=x", "LAYER=host"}
	keys := []string{"ANTHROPIC_BASE_URL=keys", "ANTHROPIC_API_KEY=keys", "CLAUDE_CODE_USE_BEDROCK=1", "LAYER=keys"}
	prov := []string{"ANTHROPIC_BASE_URL=prov", "LAYER=prov"}
	find := func(env []string, name string) []string {
		return slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return !strings.HasPrefix(strings.ToUpper(kv), name+"=") })
	}

	env := launchEnv("linux", host, keys, nil, false, "LAYER=own")
	if got := find(env, "ANTHROPIC_API_KEY"); !slices.Equal(got, []string{"ANTHROPIC_API_KEY=keys"}) {
		t.Errorf("on Anthropic the project's key is used: %v", got)
	}
	if got := find(env, "LAYER"); !slices.Equal(got, []string{"LAYER=own"}) {
		t.Errorf("Flockdeck's own come last: %v", got)
	}

	env = launchEnv("linux", host, keys, prov, true, "LAYER=own")
	if got := find(env, "ANTHROPIC_BASE_URL"); !slices.Equal(got, []string{"ANTHROPIC_BASE_URL=prov"}) {
		t.Errorf("the provider's address: %v", got)
	}
	for _, name := range provider.AccountVars() {
		if got := find(env, name); len(got) > 0 {
			t.Errorf("%v reached a session on another provider", got)
		}
	}
	if !slices.Contains(env, "PATH=x") {
		t.Error("the host's environment was dropped")
	}

	env = launchEnv("windows", []string{"Anthropic_Api_Key=h", "Claude_Code_Use_Vertex=1"}, nil, prov, true)
	if got := find(env, "ANTHROPIC_API_KEY"); len(got) > 0 || len(find(env, "CLAUDE_CODE_USE_VERTEX")) > 0 {
		t.Errorf("windows: %v", env)
	}
}

// fakeProviders has one service, "local", and counts what it readies.
type fakeProviders struct {
	mu                 sync.Mutex
	prepared, released int
	refuse             error
}

var local = provider.Provider{ID: "local", Name: "Local", Kind: proto.ProviderCustom, BaseURL: "http://127.0.0.1:9", Model: "qwen", Token: "local-token"}

func (f *fakeProviders) Find(id string) (provider.Provider, error) {
	switch {
	case provider.IsDefaultID(id):
		return provider.Anthropic(), nil
	case id == local.ID:
		return local, nil
	}
	return provider.Provider{}, errors.New("that provider is gone")
}

func (f *fakeProviders) Prepare(context.Context, provider.Provider) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != nil {
		return "", f.refuse
	}
	f.prepared++
	return local.BaseURL, nil
}

func (f *fakeProviders) Release(provider.Provider) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.released++
}

func (f *fakeProviders) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prepared, f.released
}

type projectOn struct {
	oneProject
	project proto.Project
}

func (p projectOn) Get(id string) (proto.Project, error) {
	x := p.project
	x.ID, x.Root = id, p.root
	return x, nil
}

func envOf(spec []string, name string) string {
	for _, kv := range spec {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}
	return ""
}

// A session on the project's provider runs the provider's model on its
// server, without the Anthropic key, holds the server for each launch and
// lets it go when it ends.
func TestASessionRunsOnItsProvider(t *testing.T) {
	f := newFixture(t)
	t.Setenv("ANTHROPIC_API_KEY", "from-the-host")
	providers := &fakeProviders{}
	f.o.Providers = providers
	f.o.Projects = projectOn{oneProject{f.root}, proto.Project{Provider: "local", Model: "haiku"}}

	s := f.start(t, proto.SessionStartParams{})
	spec := f.terms.started[0].spec
	if s.Provider != "local" || s.Model != "qwen" {
		t.Fatalf("session %s on %q", s.Model, s.Provider)
	}
	if i := slices.Index(spec.Argv, "--model"); i < 0 || spec.Argv[i+1] != "qwen" {
		t.Errorf("argv %v", spec.Argv)
	}
	if envOf(spec.Env, "ANTHROPIC_BASE_URL") != local.BaseURL || envOf(spec.Env, "ANTHROPIC_MODEL") != "qwen" ||
		envOf(spec.Env, "ANTHROPIC_AUTH_TOKEN") != local.Token || envOf(spec.Env, "ANTHROPIC_API_KEY") != "" {
		t.Errorf("env %v", spec.Env)
	}
	if _, err := f.Restart(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if prepared, released := providers.counts(); prepared != 2 || released != 1 {
		t.Errorf("after a restart: prepared %d, released %d", prepared, released)
	}
	if envOf(f.terms.started[1].spec.Env, "ANTHROPIC_BASE_URL") != local.BaseURL {
		t.Error("the restart left the provider")
	}
	if err := f.End(s.ID); err != nil {
		t.Fatal(err)
	}
	if prepared, released := providers.counts(); prepared != released {
		t.Errorf("after the end: prepared %d, released %d", prepared, released)
	}

	// Anthropic named for the session wins over the project's provider.
	s = f.start(t, proto.SessionStartParams{Provider: provider.DefaultID})
	spec = f.terms.started[2].spec
	if s.Provider != provider.DefaultID || s.Model != "haiku" || envOf(spec.Env, "ANTHROPIC_API_KEY") != "from-the-host" {
		t.Errorf("on Anthropic: %+v", s)
	}
}

// A provider whose server cannot be made ready refuses the start with its
// reason, before anything is started or made.
func TestAStartIsRefusedWhenTheProviderIsNotReady(t *testing.T) {
	f := newFixture(t)
	providers := &fakeProviders{refuse: &proto.Error{Code: proto.CodeUnavailable, Message: "Local is not reachable at http://127.0.0.1:9."}}
	f.o.Providers = providers
	_, err := f.Start(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Provider: "local", NewBranch: "try"})
	var coded *proto.Error
	if !errors.As(err, &coded) || coded.Message != "Local is not reachable at http://127.0.0.1:9." {
		t.Fatalf("start: %v", err)
	}
	if len(f.terms.started) != 0 || len(f.List()) != 0 {
		t.Errorf("started %d, listed %d", len(f.terms.started), len(f.List()))
	}
	if _, err := f.Start(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Provider: "removed"}); err == nil {
		t.Error("a session started on a provider that is gone")
	}
}

// The status names a project's provider when it is not Anthropic, so a
// signed-out claude does not block its sessions; another project still needs
// the sign-in.
func TestTheStatusNamesAProjectsProvider(t *testing.T) {
	f := newFixture(t)
	f.o.Providers = &fakeProviders{}
	f.o.Projects = projectOn{oneProject{f.root}, proto.Project{Provider: "local"}}
	if st := f.Account(context.Background(), "p"); st.Provider != local.Name {
		t.Errorf("on the project's provider: %+v", st)
	}
	f.o.Projects = projectOn{oneProject{f.root}, proto.Project{}}
	if st := f.Account(context.Background(), "p"); st.Provider != "" {
		t.Errorf("on Anthropic: %+v", st)
	}
}
