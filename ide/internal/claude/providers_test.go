package claude

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The layers go host, project keys, provider, Flockdeck's own, each replacing
// the one before; a session on another provider loses Anthropic's sign-in
// wherever it was set, on Windows whatever its case.
func TestLaunchEnvLayersAndSignsOutOfAnthropic(t *testing.T) {
	host := []string{"ANTHROPIC_API_KEY=host", "CLAUDE_CODE_OAUTH_TOKEN=o", "ANTHROPIC_BASE_URL=host", "PATH=x", "LAYER=host", "ANTHROPIC_CUSTOM_HEADERS=x-api-key: host"}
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
	models             []string // the model each Prepare was for
	// exclusive refuses a Prepare while a launch holds the server, as
	// Ollama does once its settings changed.
	exclusive bool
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

func (f *fakeProviders) Prepare(_ context.Context, _ provider.Provider, model string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.models = append(f.models, model)
	if f.refuse != nil {
		return "", f.refuse
	}
	if f.exclusive && f.prepared > f.released {
		return "", errors.New("end its sessions to use the new settings")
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
	// The settings file sets the same, over the user's settings, and empties
	// the ways of signing in to Anthropic.
	var settings struct{ Env map[string]string }
	if b, err := os.ReadFile(f.settingsPath(s.ID)); err != nil || json.Unmarshal(b, &settings) != nil {
		t.Fatal(err)
	}
	if e := settings.Env; e["ANTHROPIC_BASE_URL"] != local.BaseURL || e["ANTHROPIC_AUTH_TOKEN"] != local.Token || e["ANTHROPIC_MODEL"] != "qwen" {
		t.Errorf("settings env %v", e)
	}
	for _, name := range provider.AccountVars() {
		if v, ok := settings.Env[name]; !ok || v != "" {
			t.Errorf("settings env %s = %q, set: %v", name, v, ok)
		}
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
	settings.Env = nil
	if b, err := os.ReadFile(f.settingsPath(s.ID)); err != nil || json.Unmarshal(b, &settings) != nil || settings.Env != nil {
		t.Errorf("on Anthropic the settings set env %v (%v)", settings.Env, err)
	}
}

// A session that names a model of its own on a provider has the server made
// ready for that model, so it is checked and loaded as the provider's is.
func TestAProvidersServerIsReadiedForTheSessionsModel(t *testing.T) {
	f := newFixture(t)
	providers := &fakeProviders{}
	f.o.Providers = providers
	f.start(t, proto.SessionStartParams{Provider: "local", Model: "qwen-big"})
	f.start(t, proto.SessionStartParams{Provider: "local"})
	providers.mu.Lock()
	defer providers.mu.Unlock()
	if want := []string{"qwen-big", "qwen"}; !slices.Equal(providers.models, want) {
		t.Errorf("readied for %v, want %v", providers.models, want)
	}
}

// A restart on the provider the session holds lets go of it first, so a
// server whose settings changed can restart; one that then fails leaves the
// session ended, not running on the old settings. A move to another provider
// keeps the old launch until the new one is ready.
func TestARestartLetsGoOfItsServerBeforeReadyingIt(t *testing.T) {
	f := newFixture(t)
	providers := &fakeProviders{}
	f.o.Providers = providers
	s := f.start(t, proto.SessionStartParams{Provider: "local"})
	providers.mu.Lock()
	providers.exclusive = true
	providers.mu.Unlock()
	if _, err := f.Restart(context.Background(), s.ID); err != nil {
		t.Fatalf("restart on the only session: %v", err)
	}
	if prepared, released := providers.counts(); prepared != 2 || released != 1 {
		t.Errorf("prepared %d, released %d", prepared, released)
	}

	providers.mu.Lock()
	providers.refuse = errors.New("Ollama did not start")
	providers.mu.Unlock()
	if _, err := f.Restart(context.Background(), s.ID); err == nil {
		t.Fatal("the restart worked on a server that did not start")
	}
	if got := f.get(t, s.ID); got.State != proto.StateUnknown || got.PID != 0 {
		t.Errorf("after a failed restart: %s pid %d", got.State, got.PID)
	}
	if prepared, released := providers.counts(); prepared != released {
		t.Errorf("a failed restart holds the server: prepared %d, released %d", prepared, released)
	}

	providers.mu.Lock()
	providers.refuse, providers.exclusive = nil, false
	providers.mu.Unlock()
	on := f.start(t, proto.SessionStartParams{})
	before := len(f.terms.started)
	providers.mu.Lock()
	providers.refuse = errors.New("not reachable")
	providers.mu.Unlock()
	if _, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: on.ID, Provider: "local"}); err == nil {
		t.Fatal("moved to a server that is not reachable")
	}
	if got := f.get(t, on.ID); got.Provider != provider.DefaultID || got.PID == 0 || len(f.terms.started) != before {
		t.Errorf("a failed move ended the session: %+v", got)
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

// fakeLimits counts what it is told and resets at a set time.
type fakeLimits struct {
	hits    []proto.LimitReason
	cleared int
	resets  int64
	// full is a status line window at 100%.
	full bool
}

func (f *fakeLimits) Hit(r proto.LimitReason) { f.hits = append(f.hits, r) }
func (f *fakeLimits) Clear()                  { f.cleared++ }
func (f *fakeLimits) Restore(r proto.LimitReason, resetsAt int64) {
	f.hits, f.resets = append(f.hits, r), resetsAt
}
func (f *fakeLimits) State() proto.Limits {
	if len(f.hits) == 0 {
		if f.full {
			return proto.Limits{Limited: true, Reason: proto.LimitUsage, ResetsAt: f.resets}
		}
		return proto.Limits{}
	}
	return proto.Limits{Limited: true, Reason: f.hits[len(f.hits)-1], ResetsAt: f.resets}
}

// A turn on Anthropic that ends on a rate, usage or billing limit leaves the
// session limited, with the reset time when known; any other failure ends
// the turn as before, and a session on another provider is never limited.
// On an API key a rate limit is a 429 that passes, unless the status line
// has shown a window at 100%; running out of credit limits either way.
func TestATurnThatRanOutLeavesTheSessionLimited(t *testing.T) {
	cases := []struct {
		payload  string
		provider string
		key      bool // the launch signs in with an API key
		full     bool // a status line window is at 100%
		state    proto.SessionState
		reason   proto.LimitReason
	}{
		{`{"hook_event_name":"StopFailure","error":"rate_limit","error_details":"429 Too Many Requests"}`, "", false, false, proto.StateLimited, proto.LimitRate},
		{`{"hook_event_name":"StopFailure","error":"billing_error"}`, "", false, false, proto.StateLimited, proto.LimitBilling},
		{`{"hook_event_name":"StopFailure","error":"server_error"}`, "", false, false, proto.StateFinished, ""},
		{`{"hook_event_name":"StopFailure","error":"authentication_failed"}`, "", false, false, proto.StateFinished, ""},
		{`{"hook_event_name":"StopFailure","error":"rate_limit"}`, "local", false, false, proto.StateFinished, ""},
		{`{"hook_event_name":"StopFailure","error":"rate_limit"}`, "", true, false, proto.StateFinished, ""},
		{`{"hook_event_name":"StopFailure","error":"rate_limit"}`, "", true, true, proto.StateLimited, proto.LimitRate},
		{`{"hook_event_name":"StopFailure","error":"billing_error"}`, "", true, false, proto.StateLimited, proto.LimitBilling},
	}
	for _, c := range cases {
		f := newFixture(t)
		noKeyInTheEnvironment(t)
		if c.key {
			t.Setenv("ANTHROPIC_API_KEY", "sk-test")
		}
		limits := &fakeLimits{resets: 1765738800, full: c.full}
		f.o.Providers, f.o.Limits = &fakeProviders{}, limits
		s := f.start(t, proto.SessionStartParams{Provider: c.provider})
		f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
		e, err := parse([]byte(c.payload))
		if err != nil {
			t.Fatal(err)
		}
		f.Apply(s.ID, s.LaunchID, e)
		got := f.get(t, s.ID)
		if got.State != c.state {
			t.Errorf("%s on %q, key %v, window full %v: state %s, want %s", c.payload, c.provider, c.key, c.full, got.State, c.state)
		}
		if c.reason == "" {
			if got.Limit != nil || len(limits.hits) != 0 {
				t.Errorf("%s on %q: limit %+v, told %v", c.payload, c.provider, got.Limit, limits.hits)
			}
			if c.key {
				f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "again"})
				f.Apply(s.ID, s.LaunchID, Event{Name: "Stop"})
				if limits.cleared != 0 {
					t.Error("a turn on a key that ended well cleared the subscription's limit")
				}
			}
			continue
		}
		// A launch on a key neither sets nor clears the subscription's
		// limit, and its credit has no reset time.
		told, cleared, resets := 1, 1, limits.resets
		if c.key {
			told, cleared = 0, 0
			if c.reason == proto.LimitBilling {
				resets = 0
			}
		}
		if got.Limit == nil || got.Limit.Reason != c.reason || got.Limit.ResetsAt != resets || len(limits.hits) != told {
			t.Errorf("%s, key %v: limit %+v, told %v", c.payload, c.key, got.Limit, limits.hits)
		}
		f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "again"})
		f.Apply(s.ID, s.LaunchID, Event{Name: "Stop"})
		if got := f.get(t, s.ID); got.Limit != nil || got.State != proto.StateFinished || limits.cleared != cleared {
			t.Errorf("after a turn that ended well, key %v: %+v, cleared %d", c.key, got, limits.cleared)
		}
	}
}

// Continue locally starts the session again on the provider with --resume,
// the provider's model and its server, and marks it as moved; moving back
// resumes it on Anthropic with the project's model and no mark.
func TestContinueLocallyResumesTheConversationOnTheProvider(t *testing.T) {
	f := newFixture(t)
	t.Setenv("ANTHROPIC_API_KEY", "from-the-host")
	providers := &fakeProviders{}
	f.o.Providers, f.o.Limits = providers, &fakeLimits{}
	f.o.Projects = projectOn{oneProject{f.root}, proto.Project{Model: "opus"}}
	s := f.start(t, proto.SessionStartParams{})
	f.conversations(t, [2]string{s.ConversationID, `{"type":"user","message":{"content":"go"}}`})
	f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	// On the host's key, so credit is what runs out.
	f.Apply(s.ID, s.LaunchID, Event{Name: "StopFailure", Error: "billing_error"})

	moved, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Provider != "local" || moved.Model != "qwen" || moved.MovedFrom != provider.DefaultID || moved.Limit != nil || moved.State == proto.StateLimited {
		t.Fatalf("moved: %+v", moved)
	}
	spec := f.terms.started[1].spec
	if i := slices.Index(spec.Argv, "--resume"); i < 0 || spec.Argv[i+1] != s.ConversationID {
		t.Errorf("argv %v does not resume the conversation", spec.Argv)
	}
	if i := slices.Index(spec.Argv, "--model"); i < 0 || spec.Argv[i+1] != "qwen" {
		t.Errorf("argv %v", spec.Argv)
	}
	if envOf(spec.Env, "ANTHROPIC_BASE_URL") != local.BaseURL || envOf(spec.Env, "ANTHROPIC_API_KEY") != "" {
		t.Errorf("env %v", spec.Env)
	}

	back, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: provider.DefaultID})
	if err != nil {
		t.Fatal(err)
	}
	if back.Provider != provider.DefaultID || back.Model != "opus" || back.MovedFrom != "" {
		t.Fatalf("back: %+v", back)
	}
	spec = f.terms.started[2].spec
	if i := slices.Index(spec.Argv, "--resume"); i < 0 || spec.Argv[i+1] != s.ConversationID {
		t.Errorf("argv %v does not resume the conversation", spec.Argv)
	}
	if envOf(spec.Env, "ANTHROPIC_API_KEY") != "from-the-host" {
		t.Errorf("env %v", spec.Env)
	}
	// Nothing the provider set is left: not in the process's env, and not in
	// the settings file, which Claude Code puts over it.
	for _, kv := range provider.ClaudeEnv(local, local.BaseURL, "qwen") {
		name, _, _ := strings.Cut(kv, "=")
		if v := envOf(spec.Env, name); v != "" {
			t.Errorf("back on Anthropic, %s = %q", name, v)
		}
	}
	var settings struct{ Env map[string]string }
	if b, err := os.ReadFile(f.settingsPath(s.ID)); err != nil || json.Unmarshal(b, &settings) != nil || settings.Env != nil {
		t.Errorf("back on Anthropic the settings set env %v (%v)", settings.Env, err)
	}
	if prepared, released := providers.counts(); prepared != 1 || released != 1 {
		t.Errorf("the local server: prepared %d, released %d", prepared, released)
	}

	if _, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: "gone"}); err == nil {
		t.Error("moved to a provider there is not")
	}
	if got := f.get(t, s.ID); got.Provider != provider.DefaultID {
		t.Errorf("a refused move changed the session: %+v", got)
	}
}

// A session that ran out is still out after the host restarts, until the
// reset passes, and stays so once started again; where it moved from is
// kept, so the way back is still offered.
func TestALimitOutlastsARestartUntilItResets(t *testing.T) {
	f := newFixture(t)
	noKeyInTheEnvironment(t)
	f.o.Providers, f.o.Limits = &fakeProviders{}, &fakeLimits{resets: time.Now().Add(time.Hour).Unix()}
	out := f.start(t, proto.SessionStartParams{})
	f.Apply(out.ID, out.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	f.Apply(out.ID, out.LaunchID, Event{Name: "StopFailure", Error: "rate_limit"})
	passed := f.start(t, proto.SessionStartParams{})
	f.Apply(passed.ID, passed.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	f.o.Limits = &fakeLimits{resets: time.Now().Add(-time.Minute).Unix()}
	f.Apply(passed.ID, passed.LaunchID, Event{Name: "StopFailure", Error: "rate_limit"})
	moved := f.start(t, proto.SessionStartParams{})
	f.mu.Lock()
	f.sessions[2].MovedFrom, f.sessions[2].Provider = provider.DefaultID, "local"
	f.save()
	f.mu.Unlock()

	seeded := &fakeLimits{}
	f.o.Limits = seeded
	m, _ := f.reopen(t)
	got := sessionOf(t, m, out.ID)
	if got.State != proto.StateLimited || got.Limit == nil || got.Limit.Reason != proto.LimitRate {
		t.Errorf("after the restart: %+v", got)
	}
	// The limits say so too, with the session's reset time.
	if !slices.Equal(seeded.hits, []proto.LimitReason{proto.LimitRate}) || seeded.resets != got.Limit.ResetsAt {
		t.Errorf("the limits after the restart: %v until %d", seeded.hits, seeded.resets)
	}
	// One that ran out on an API key was not the subscription's.
	m.mu.Lock()
	for _, s := range m.sessions {
		s.keyed = true
	}
	m.save()
	m.mu.Unlock()
	f.o.Limits = &fakeLimits{}
	if keyed, _ := f.reopen(t); len(f.o.Limits.(*fakeLimits).hits) != 0 || sessionOf(t, keyed, out.ID).State != proto.StateLimited {
		t.Errorf("a limit on a key reached the limits: %v", f.o.Limits.(*fakeLimits).hits)
	}
	m.mu.Lock()
	for _, s := range m.sessions {
		s.keyed = false
	}
	m.mu.Unlock()
	if got := sessionOf(t, m, passed.ID); got.State == proto.StateLimited || got.Limit != nil {
		t.Errorf("a limit that has reset came back: %+v", got)
	}
	if got := sessionOf(t, m, moved.ID); got.MovedFrom != provider.DefaultID || got.Provider != "local" {
		t.Errorf("where it moved from was lost: %+v", got)
	}

	f.Manager = m
	if _, err := m.Restart(context.Background(), out.ID); err != nil {
		t.Fatal(err)
	}
	s := sessionOf(t, m, out.ID)
	m.Apply(s.ID, s.LaunchID, Event{Name: "SessionStart", Source: "resume", SessionID: s.ConversationID})
	if got := sessionOf(t, m, out.ID); got.State != proto.StateLimited {
		t.Errorf("started again: %s", got.State)
	}
	m.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "again"})
	if got := sessionOf(t, m, out.ID); got.State != proto.StateWorking || got.Limit != nil {
		t.Errorf("after a prompt: %+v", got)
	}
}

// A refusal the user can fix ends with what to do once it is fixed, and that
// is the session's own next step: a move says to move it again, a start to
// start it again.
func TestARefusalSaysToDoAgainWhatWasBeingDone(t *testing.T) {
	f := newFixture(t)
	providers := &fakeProviders{}
	f.o.Providers, f.o.Limits = providers, &fakeLimits{}
	s := f.start(t, proto.SessionStartParams{})
	providers.refuse = &provider.Refusal{Why: "Ollama is not installed on this machine", Fix: "Get it from ollama.com"}

	_, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: "local"})
	var coded *proto.Error
	if !errors.As(err, &coded) || coded.Code != proto.CodeUnavailable ||
		coded.Message != "Ollama is not installed on this machine. Get it from ollama.com, then move the session again." {
		t.Errorf("move: %v", err)
	}
	_, err = f.Start(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: s.ProjectID}, Provider: "local"})
	if !errors.As(err, &coded) || coded.Message != "Ollama is not installed on this machine. Get it from ollama.com, then start the session again." {
		t.Errorf("start: %v", err)
	}
}

// Credit that ran out has no reset time. Once the person clears the limit it
// stays cleared through a restart, while the session still shows it ran out;
// running out again after that is told again.
func TestAClearedLimitStaysClearedAfterARestart(t *testing.T) {
	f := newFixture(t)
	noKeyInTheEnvironment(t)
	f.o.Providers, f.o.Limits = &fakeProviders{}, &fakeLimits{}
	out := f.start(t, proto.SessionStartParams{})
	f.Apply(out.ID, out.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	f.Apply(out.ID, out.LaunchID, Event{Name: "StopFailure", Error: "billing_error"})
	f.LimitCleared()

	f.o.Limits = &fakeLimits{}
	m, _ := f.reopen(t)
	if hits := f.o.Limits.(*fakeLimits).hits; len(hits) != 0 {
		t.Errorf("a cleared limit came back after the restart: %v", hits)
	}
	if got := sessionOf(t, m, out.ID); got.State != proto.StateLimited || got.Limit == nil {
		t.Errorf("the session after the restart: %+v", got)
	}

	f.Apply(out.ID, out.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	f.Apply(out.ID, out.LaunchID, Event{Name: "StopFailure", Error: "billing_error"})
	f.o.Limits = &fakeLimits{}
	f.reopen(t)
	if hits := f.o.Limits.(*fakeLimits).hits; !slices.Equal(hits, []proto.LimitReason{proto.LimitBilling}) {
		t.Errorf("running out again, after the restart: %v", hits)
	}
}

// A session moved in the middle of its turn says the turn stopped part way,
// as Move back moves every moved session whatever each is doing. One moved
// between turns says nothing of it.
func TestAMoveDuringATurnSaysTheTurnStopped(t *testing.T) {
	f := newFixture(t)
	f.o.Providers, f.o.Limits = &fakeProviders{}, &fakeLimits{}
	s := f.start(t, proto.SessionStartParams{})
	f.conversations(t, [2]string{s.ConversationID, `{"type":"user","message":{"content":"go"}}`})
	f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	moved, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(moved.Notice, "during its turn") {
		t.Fatalf("moved during a turn, the notice is %q", moved.Notice)
	}
	f.Apply(moved.ID, moved.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "carry on"})
	f.Apply(moved.ID, moved.LaunchID, Event{Name: "Stop"})
	back, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: provider.DefaultID})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(back.Notice, "during its turn") {
		t.Fatalf("moved between turns, the notice is %q", back.Notice)
	}
}

// A move asked to wait for the turn leaves a working session at work and says
// where it is going, then moves it once the turn ends, with nothing cut short
// to tell. One between turns moves at once.
func TestAMoveAfterTheTurnWaitsForItToEnd(t *testing.T) {
	f := newFixture(t)
	f.o.Providers, f.o.Limits = &fakeProviders{}, &fakeLimits{}
	s := f.start(t, proto.SessionStartParams{})
	f.conversations(t, [2]string{s.ConversationID, `{"type":"user","message":{"content":"go"}}`})
	f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
	waiting, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: "local", AfterTurn: true})
	if err != nil {
		t.Fatal(err)
	}
	if waiting.MovingTo != "local" || waiting.Provider == "local" || len(f.terms.started) != 1 {
		t.Fatalf("while working: %+v, %d launches", waiting, len(f.terms.started))
	}
	f.Apply(s.ID, s.LaunchID, Event{Name: "Stop"})
	waitFor(t, "the move once the turn ended", func() bool {
		got := f.get(t, s.ID)
		return got.Provider == "local" && got.MovingTo == "" && got.LaunchID != s.LaunchID
	})
	if got := f.get(t, s.ID); strings.Contains(got.Notice, "during its turn") {
		t.Errorf("a move after the turn says %q", got.Notice)
	}
	moved := f.get(t, s.ID)
	f.Apply(moved.ID, moved.LaunchID, Event{Name: "SessionStart"})
	back, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: provider.DefaultID, AfterTurn: true})
	if err != nil {
		t.Fatal(err)
	}
	if back.MovingTo != "" || back.Provider != provider.DefaultID {
		t.Fatalf("between turns: %+v", back)
	}
}

// A second window's move to where the session already runs, arriving once
// the first window's has been made, leaves it be: starting it again would
// cut short the turn it began since, and a move after the turn is not
// waited for.
func TestASecondMoveToTheSameProviderLeavesTheSessionBe(t *testing.T) {
	f := newFixture(t)
	f.o.Providers, f.o.Limits = &fakeProviders{}, &fakeLimits{}
	s := f.start(t, proto.SessionStartParams{})
	f.conversations(t, [2]string{s.ConversationID, `{"type":"user","message":{"content":"go"}}`})
	moved, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: "local"})
	if err != nil {
		t.Fatal(err)
	}
	f.Apply(moved.ID, moved.LaunchID, Event{Name: "SessionStart"})
	f.Apply(moved.ID, moved.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "carry on"})
	launches := len(f.terms.started)
	for _, afterTurn := range []bool{false, true} {
		again, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: "local", AfterTurn: afterTurn})
		if err != nil {
			t.Fatal(err)
		}
		if again.LaunchID != moved.LaunchID || len(f.terms.started) != launches {
			t.Errorf("after turn %v: started again, %d launches", afterTurn, len(f.terms.started))
		}
		if again.MovingTo != "" || again.State != proto.StateWorking || strings.Contains(again.Notice, "during its turn") {
			t.Errorf("after turn %v: %+v", afterTurn, again)
		}
	}
	// It is free for the next action, not left claimed.
	if _, err := f.MoveTo(context.Background(), proto.SessionMoveParams{ID: s.ID, Provider: provider.DefaultID}); err != nil {
		t.Errorf("a move back afterwards: %v", err)
	}
}

// A turn that ended on an error that is not a limit says so, with what to do
// and Claude Code's own words, where it would otherwise read as finished.
// Telling the session something next clears it, and a limit has none: the
// session's limit says it.
func TestATurnThatFailedSaysWhyAndWhatToDo(t *testing.T) {
	long := strings.Repeat("x", detailLimit+10)
	cases := []struct {
		payload  string
		provider string
		want     []string
	}{
		{`{"hook_event_name":"StopFailure","error":"authentication_failed","error_details":"401 {\"type\":\"error\"}\n invalid x-api-key"}`, "", []string{"refused Claude Code's sign-in", "Settings > Claude and API keys", `Claude Code said: 401 {"type":"error"} invalid x-api-key`}},
		{`{"hook_event_name":"StopFailure","error":"authentication_failed"}`, "local", []string{"refused its key", "Settings > Providers"}},
		{`{"hook_event_name":"StopFailure","error":"invalid_request","error_details":"model: claude-nope"}`, "", []string{"model name it does not know", "/model", "Claude Code said: model: claude-nope"}},
		{`{"hook_event_name":"StopFailure","error":"server_error"}`, "", []string{"at the API's end", "in a moment"}},
		{`{"hook_event_name":"StopFailure","error":"rate_limit"}`, "local", []string{"too many requests"}},
		{`{"hook_event_name":"StopFailure","error":"billing_error"}`, "local", []string{"the account's billing"}},
		{`{"hook_event_name":"StopFailure","error":"max_output_tokens"}`, "", []string{"the most Claude Code can write at once"}},
		{`{"hook_event_name":"StopFailure","error":"something_new"}`, "", []string{"stopped on an error", "terminal shows what Claude Code said"}},
		{`{"hook_event_name":"StopFailure","error":"unknown","error_details":"` + long + `"}`, "", []string{"Claude Code said: " + long[:detailLimit] + "…"}},
		{`{"hook_event_name":"StopFailure","error":"billing_error"}`, "", nil},
		{`{"hook_event_name":"Stop"}`, "", nil},
	}
	for _, c := range cases {
		f := newFixture(t)
		noKeyInTheEnvironment(t)
		f.o.Providers, f.o.Limits = &fakeProviders{}, &fakeLimits{}
		s := f.start(t, proto.SessionStartParams{Provider: c.provider})
		f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
		e, err := parse([]byte(c.payload))
		if err != nil {
			t.Fatal(err)
		}
		f.Apply(s.ID, s.LaunchID, e)
		got := f.get(t, s.ID).Notice
		if c.want == nil && got != "" {
			t.Errorf("%s on %q: notice %q, want none", c.payload, c.provider, got)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s on %q: notice %q does not say %q", c.payload, c.provider, got, w)
			}
		}
		if strings.Contains(got, long) {
			t.Errorf("notice %q repeats more than %d characters of Claude Code's words", got, detailLimit)
		}
		f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "carry on"})
		if n := f.get(t, s.ID).Notice; n != "" {
			t.Errorf("%s: the next prompt left the notice %q", c.payload, n)
		}
	}
}

// A session that ran out stops saying so once its reset time has come, as a
// restart would have it, and not before; one out of credit, with no reset
// time, stays out.
func TestASessionThatRanOutIsFreeOnceItsResetHasCome(t *testing.T) {
	f := newFixture(t)
	noKeyInTheEnvironment(t)
	at := time.Unix(1765738800, 0)
	limits := &fakeLimits{resets: at.Add(time.Hour).Unix()}
	f.o.Providers, f.o.Limits = &fakeProviders{}, limits
	f.clock = func() time.Time { return at }
	ranOut := func(payload string) proto.Session {
		s := f.start(t, proto.SessionStartParams{})
		f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit", Prompt: "go"})
		e, err := parse([]byte(payload))
		if err != nil {
			t.Fatal(err)
		}
		f.Apply(s.ID, s.LaunchID, e)
		return s
	}
	usage := ranOut(`{"hook_event_name":"StopFailure","error":"rate_limit"}`)
	limits.resets = 0 // credit that ran out has no reset time
	credit := ranOut(`{"hook_event_name":"StopFailure","error":"billing_error"}`)
	f.UsageReset()
	if got := f.get(t, usage.ID); got.State != proto.StateLimited || got.Limit == nil {
		t.Fatalf("free before its reset: %+v", got)
	}
	f.clock = func() time.Time { return at.Add(9 * time.Hour) } // slept through it
	f.UsageReset()
	if got := f.get(t, usage.ID); got.State != proto.StateIdle || got.Limit != nil {
		t.Errorf("past its reset: state %s, limit %+v", got.State, got.Limit)
	}
	if got := f.get(t, credit.ID); got.State != proto.StateLimited || got.Limit == nil {
		t.Errorf("out of credit: state %s, limit %+v", got.State, got.Limit)
	}
}
