package provider

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func envMap(env []string) map[string]string {
	out := map[string]string{}
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		out[name] = value
	}
	return out
}

// A service's environment is the plan's table, filled from its address and
// the session's model, with the provider's own variables last.
func TestClaudeEnvFillsTheTableAndTheProvidersVariablesWin(t *testing.T) {
	p := Provider{ID: "s", Name: "Service", Kind: proto.ProviderCustom, BaseURL: "http://127.0.0.1:8080", Token: "tok", Model: "qwen",
		Env: []proto.EnvPair{{Name: "API_TIMEOUT_MS", Value: "60000"}}}
	env := ClaudeEnv(p, "http://127.0.0.1:8080", "chosen")
	got := envMap(env)
	if len(got) != len(env) {
		t.Fatalf("a variable is set twice: %v", env)
	}
	want := map[string]string{
		"ANTHROPIC_BASE_URL": "http://127.0.0.1:8080", "ANTHROPIC_AUTH_TOKEN": "tok",
		"ANTHROPIC_MODEL": "chosen", "ANTHROPIC_DEFAULT_OPUS_MODEL": "chosen", "ANTHROPIC_DEFAULT_SONNET_MODEL": "chosen",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL": "chosen", "CLAUDE_CODE_SUBAGENT_MODEL": "chosen", "ANTHROPIC_CUSTOM_MODEL_OPTION": "chosen",
		"CLAUDE_CODE_ATTRIBUTION_HEADER": "0", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
		"CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS": "1", "MAX_THINKING_TOKENS": "0",
		"API_TIMEOUT_MS": "60000", "CLAUDE_CODE_MAX_OUTPUT_TOKENS": "16000",
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("%s = %q, want %q", name, got[name], value)
		}
	}
	if _, ok := got["CLAUDE_CODE_MAX_CONTEXT_TOKENS"]; ok {
		t.Error("a service's context length is not known")
	}

	ollama := Provider{Kind: proto.ProviderOllama, Model: "qwen", ContextLength: 32768}
	got = envMap(ClaudeEnv(ollama, "http://127.0.0.1:11435", "qwen"))
	if got["CLAUDE_CODE_MAX_CONTEXT_TOKENS"] != "32768" || got["ANTHROPIC_AUTH_TOKEN"] == "" {
		t.Errorf("ollama env %v", got)
	}
	if env := ClaudeEnv(Anthropic(), "", "opus"); env != nil {
		t.Errorf("Anthropic adds %v", env)
	}
}

func TestChooseFollowsTheSelectionOrder(t *testing.T) {
	local := Provider{ID: "local", Name: "Local", Kind: proto.ProviderOllama, Model: "qwen"}
	find := func(id string) (Provider, error) {
		switch id {
		case DefaultID:
			return Anthropic(), nil
		case "local":
			return local, nil
		}
		return Provider{}, errors.New("gone")
	}
	for _, c := range []struct {
		name                   string
		session, role, project Choice
		provider, model        string
	}{
		{name: "nothing named", provider: DefaultID},
		{name: "project", project: Choice{Provider: "local"}, provider: "local", model: "qwen"},
		{name: "role over project", role: Choice{Provider: DefaultID}, project: Choice{Provider: "local"}, provider: DefaultID},
		{name: "session over role", session: Choice{Provider: "local"}, role: Choice{Provider: DefaultID}, provider: "local", model: "qwen"},
		{name: "Anthropic: role's model, then project's", role: Choice{Model: "haiku"}, project: Choice{Model: "opus"}, provider: DefaultID, model: "haiku"},
		{name: "Anthropic: project's model", project: Choice{Model: "opus"}, provider: DefaultID, model: "opus"},
		{name: "a local provider's model wins over the role's and project's", role: Choice{Provider: "local", Model: "haiku"}, project: Choice{Model: "opus"}, provider: "local", model: "qwen"},
		{name: "unless the session names one", session: Choice{Model: "qwen-big"}, project: Choice{Provider: "local", Model: "opus"}, provider: "local", model: "qwen-big"},
	} {
		p, model, err := Choose(find, c.session, c.role, c.project)
		if err != nil || p.ID != c.provider || model != c.model {
			t.Errorf("%s: %s %q %v", c.name, p.ID, model, err)
		}
	}
	if _, _, err := Choose(find, Choice{}, Choice{}, Choice{Provider: "removed"}); err == nil {
		t.Error("a provider that is gone was chosen")
	}
}

func TestAProviderIsCheckedBeforeItIsKept(t *testing.T) {
	service := Provider{Name: "S", Kind: proto.ProviderCustom, BaseURL: "https://example.test", Model: "m"}
	ollama := Provider{Name: "O", Kind: proto.ProviderOllama, Model: "qwen"}
	with := func(p Provider, change func(*Provider)) Provider { change(&p); return p }
	refused := map[string]Provider{
		"no model":                         with(service, func(p *Provider) { p.Model = "" }),
		"model as an option":               with(service, func(p *Provider) { p.Model = "--dangerously-skip-permissions" }),
		"no address":                       with(service, func(p *Provider) { p.BaseURL = "" }),
		"address not http":                 with(service, func(p *Provider) { p.BaseURL = "file:///etc" }),
		"address with /v1":                 with(service, func(p *Provider) { p.BaseURL = "https://example.test/v1/" }),
		"hidden name":                      with(service, func(p *Provider) { p.Name = "S‮" }),
		"PATH":                             with(service, func(p *Provider) { p.Env = []proto.EnvPair{{Name: "PATH", Value: "x"}} }),
		"a loader's variable":              with(service, func(p *Provider) { p.Env = []proto.EnvPair{{Name: "LD_PRELOAD", Value: "x"}} }),
		"a secret in env":                  with(service, func(p *Provider) { p.Env = []proto.EnvPair{{Name: "ANTHROPIC_API_KEY", Value: "x"}} }),
		"custom headers":                   with(service, func(p *Provider) { p.Env = []proto.EnvPair{{Name: "ANTHROPIC_CUSTOM_HEADERS", Value: "x-api-key: k"}} }),
		"a query in the address":           with(service, func(p *Provider) { p.BaseURL = "https://example.test/?key=k" }),
		"a fragment in the models address": with(service, func(p *Provider) { p.ModelsURL = "https://example.test/models#k" }),
		"an empty query":                   with(service, func(p *Provider) { p.ModelsURL = "https://example.test/models?" }),
		"a variable twice": with(service, func(p *Provider) {
			p.Env = []proto.EnvPair{{Name: "API_TIMEOUT_MS", Value: "1"}, {Name: "API_TIMEOUT_MS", Value: "2"}}
		}),
		"a value of two lines":  with(service, func(p *Provider) { p.Env = []proto.EnvPair{{Name: "DISABLE_TELEMETRY", Value: "1\n2"}} }),
		"the Ollama app's port": with(ollama, func(p *Provider) { p.Port = 11434 }),
		"an unknown cache":      with(ollama, func(p *Provider) { p.KVCacheType = "q2" }),
		"a bad idle timeout":    with(ollama, func(p *Provider) { p.IdleTimeout = "soon" }),
		"the built-in kind":     with(service, func(p *Provider) { p.Kind = proto.ProviderAnthropic }),
	}
	// Where requests go and how they sign in is the address's and the
	// token's, or a provider's variable could send its token elsewhere.
	for _, name := range proto.ProviderReservedEnv {
		refused[name] = with(service, func(p *Provider) { p.Env = []proto.EnvPair{{Name: name, Value: "https://elsewhere.test"}} })
	}
	for name, p := range refused {
		if _, err := checked(p); err == nil {
			t.Errorf("%s was kept", name)
		}
	}
	allowed := with(service, func(p *Provider) {
		p.Env = []proto.EnvPair{{Name: "MAX_THINKING_TOKENS", Value: "0"}, {Name: "DISABLE_TELEMETRY", Value: "1"}, {Name: "CLAUDE_CODE_MAX_OUTPUT_TOKENS", Value: "8000"}}
	})
	if _, err := checked(allowed); err != nil {
		t.Errorf("allowed variables refused: %v", err)
	}
	got, err := checked(ollama)
	if err != nil || got.ContextLength != 65536 || got.KVCacheType != "q8_0" || got.Parallel != 1 || got.IdleTimeout != "10m" || got.Port != 11435 {
		t.Errorf("ollama defaults: %+v %v", got, err)
	}
	if got.Address() != "http://127.0.0.1:11435" || got.ModelsAt(got.Address()) != "http://127.0.0.1:11435/api/tags" {
		t.Errorf("ollama address %s", got.Address())
	}
}

// A session on another provider always has ANTHROPIC_AUTH_TOKEN, in its
// environment and its settings file, a placeholder when the provider has no
// token. Claude Code takes it before an apiKeyHelper the user set up, so the
// helper's key never goes to that server. The default provider adds none.
func TestASessionOnAProviderAlwaysHasItsOwnToken(t *testing.T) {
	p := Provider{ID: "x", Name: "X", Kind: proto.ProviderCustom, BaseURL: "https://example.test", Model: "m"}
	env := SettingsEnv(p, p.BaseURL, p.Model)
	if env["ANTHROPIC_AUTH_TOKEN"] != placeholderToken || !slices.Contains(ClaudeEnv(p, p.BaseURL, p.Model), "ANTHROPIC_AUTH_TOKEN="+placeholderToken) {
		t.Errorf("no token: settings %q", env["ANTHROPIC_AUTH_TOKEN"])
	}
	p.Token = "sk-x"
	if got := SettingsEnv(p, p.BaseURL, p.Model)["ANTHROPIC_AUTH_TOKEN"]; got != "sk-x" {
		t.Errorf("with a token: %q", got)
	}
	if SettingsEnv(Anthropic(), "", "opus") != nil {
		t.Error("Anthropic's settings set env")
	}
}

// onSystem runs the checks as on a machine with system goos.
func onSystem(t *testing.T, goos string) {
	t.Helper()
	was := hostOS
	hostOS = goos
	t.Cleanup(func() { hostOS = was })
}

// An mlx-asm provider names files on the machine by full path, and runs
// only on a Mac, where mlx-asm serves.
func TestAnMLXASMProviderIsCheckedBeforeItIsKept(t *testing.T) {
	dir := t.TempDir()
	mlx := Provider{Name: "M", Kind: proto.ProviderMLXASM, ModelPath: filepath.Join(dir, "Qwen4.gguf")}
	with := func(p Provider, change func(*Provider)) Provider { change(&p); return p }
	onSystem(t, "darwin")
	got, err := checked(mlx)
	if err != nil || got.Model != MLXASMModel || got.ContextLength != DefaultContextLength ||
		got.IdleTimeout != DefaultIdleTimeout || got.Port != DefaultMLXASMPort || got.DraftCount != 0 {
		t.Errorf("mlx-asm defaults: %+v %v", got, err)
	}
	if got.Address() != "http://127.0.0.1:11436" || got.ModelsAt(got.Address()) != "http://127.0.0.1:11436/v1/models" {
		t.Errorf("mlx-asm address %s", got.Address())
	}
	if env := envMap(ClaudeEnv(got, got.Address(), got.Model)); env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"] != "65536" {
		t.Errorf("claude is not told the context length: %v", env)
	}
	drafted, err := checked(with(mlx, func(p *Provider) { p.DraftPath = filepath.Join(dir, "draft.gguf") }))
	if err != nil || drafted.DraftCount != DefaultDraftCount {
		t.Errorf("a draft model's count: %+v %v", drafted, err)
	}
	if _, err := checked(with(mlx, func(p *Provider) { p.Q4, p.Program = true, filepath.Join(dir, "build", "mlx-asm") })); err != nil {
		t.Errorf("4-bit weights with a program path refused: %v", err)
	}
	refused := map[string]Provider{
		"no model file":                        with(mlx, func(p *Provider) { p.ModelPath = "" }),
		"a relative model file":                with(mlx, func(p *Provider) { p.ModelPath = "Qwen4.gguf" }),
		"a model not GGUF":                     with(mlx, func(p *Provider) { p.ModelPath = filepath.Join(dir, "Qwen4.bin") }),
		"a relative draft":                     with(mlx, func(p *Provider) { p.DraftPath = "draft.gguf" }),
		"a relative program":                   with(mlx, func(p *Provider) { p.Program = "build/mlx-asm" }),
		"more draft tokens than mlx-asm takes": with(mlx, func(p *Provider) { p.DraftPath, p.DraftCount = filepath.Join(dir, "d.gguf"), 8 }),
		"a short context":                      with(mlx, func(p *Provider) { p.ContextLength = 1024 }),
		"a privileged port":                    with(mlx, func(p *Provider) { p.Port = 80 }),
		"a program of two lines":               with(mlx, func(p *Provider) { p.Program = filepath.Join(dir, "mlx-asm\nx") }),
	}
	for name, p := range refused {
		if _, err := checked(p); err == nil {
			t.Errorf("%s was kept", name)
		}
	}
	for _, goos := range []string{"linux", "windows"} {
		onSystem(t, goos)
		if _, err := checked(mlx); err == nil || !strings.Contains(err.Error(), "only on a Mac") {
			t.Errorf("on %s = %v, want refused with the reason", goos, err)
		}
	}
}

// mlx-asm is offered other than on a Mac too, with why it cannot run there.
func TestTheMLXASMPresetSaysWhyItCannotRun(t *testing.T) {
	preset := func() proto.ProviderPreset {
		i := slices.IndexFunc(Presets(), func(p proto.ProviderPreset) bool { return p.Provider.Kind == proto.ProviderMLXASM })
		if i < 0 {
			t.Fatal("no mlx-asm preset")
		}
		return Presets()[i]
	}
	onSystem(t, "darwin")
	if got := preset().Unavailable; got != "" {
		t.Errorf("on a Mac the preset says %q", got)
	}
	onSystem(t, "linux")
	if got := preset().Unavailable; got != "mlx-asm serves models only on a Mac. Use it on a Mac, or add a Local (Ollama) provider." {
		t.Errorf("on Linux the preset says %q", got)
	}
}

// The kinds whose server runs on the machine read alike, "Local (...)", so
// they are found together when choosing what to add.
func TestLocalPresetsAreNamedAlike(t *testing.T) {
	for _, p := range Presets() {
		local := p.Provider.Kind == proto.ProviderOllama || p.Provider.Kind == proto.ProviderMLXASM
		if local != strings.HasPrefix(p.Name, "Local (") || p.Name != p.Provider.Name {
			t.Errorf("preset %q (kind %s, provider named %q)", p.Name, p.Provider.Kind, p.Provider.Name)
		}
	}
}
