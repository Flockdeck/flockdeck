// Package provider keeps the servers Claude Code can be started against: the
// built-in Anthropic one, an Anthropic-compatible service, a local Ollama, or
// an mlx-asm the user built.
// A provider is a named environment for claude. Its token goes in and never
// comes back out of the host's API.
package provider

import (
	"cmp"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/keys"
	"github.com/jmwri/flockdeck/ide/proto"
)

// DefaultID is the built-in Anthropic provider's id.
const DefaultID = "anthropic"

// The Ollama server's settings when none are given, for the checks here and
// for the runtime that runs it.
const (
	DefaultContextLength = 65536
	DefaultKVCacheType   = "q8_0"
	DefaultParallel      = 1
	DefaultIdleTimeout   = "10m"
	DefaultPort          = 11435
	// ollamaAppPort is where the Ollama app runs its own server, with
	// settings Flockdeck cannot change.
	ollamaAppPort = 11434
)

// An mlx-asm provider's settings when none are given.
const (
	// MLXASMModel is the model mlx-asm serves, which it names so in its
	// list; it answers every request with it, whatever the request names.
	MLXASMModel       = "qwen4-35b-a3b"
	DefaultMLXASMPort = 11436
	DefaultDraftCount = 7
	DefaultBackend    = "auto"
	maxDraftCount     = 16
	maxThreads        = 256
)

// backends are what an mlx-asm provider can run on: auto is metal on a Mac
// and asm elsewhere.
var backends = []string{"auto", "metal", "asm"}

// hostOS is the machine's system, which tests change.
var hostOS = runtime.GOOS

// MLXASMUnavailable is why mlx-asm cannot run on a machine with system
// goos, or nil.
func MLXASMUnavailable(goos string) *Refusal {
	if goos == "windows" {
		return &Refusal{Why: "mlx-asm does not run on Windows", Fix: "Use it on a Mac or a Linux machine, or add a Local (Ollama) provider"}
	}
	return nil
}

// unavailableText is why a preset of mlx-asm cannot run here, or "".
func unavailableText(goos string) string {
	if r := MLXASMUnavailable(goos); r != nil {
		return r.Error() + "."
	}
	return ""
}

// Provider is a provider as the host keeps it, token included.
type Provider struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Kind      proto.ProviderKind `json:"kind"`
	BaseURL   string             `json:"baseUrl,omitempty"`
	Token     string             `json:"token,omitempty"`
	Model     string             `json:"model,omitempty"`
	ModelsURL string             `json:"modelsUrl,omitempty"`
	Env       []proto.EnvPair    `json:"env,omitempty"`

	ContextLength int    `json:"contextLength,omitempty"`
	KVCacheType   string `json:"kvCacheType,omitempty"`
	Parallel      int    `json:"parallel,omitempty"`
	IdleTimeout   string `json:"idleTimeout,omitempty"`
	Port          int    `json:"port,omitempty"`

	Program    string `json:"program,omitempty"`
	ModelPath  string `json:"modelPath,omitempty"`
	DraftPath  string `json:"draftPath,omitempty"`
	DraftCount int    `json:"draftCount,omitempty"`
	Backend    string `json:"backend,omitempty"`
	Q4         bool   `json:"q4,omitempty"`
	Threads    int    `json:"threads,omitempty"`
}

// Anthropic is the built-in provider: Claude Code as it is set up on the
// computer, with nothing added to its environment.
func Anthropic() Provider {
	return Provider{ID: DefaultID, Name: "Anthropic", Kind: proto.ProviderAnthropic}
}

// IsDefault says whether p runs Claude Code as it is set up.
func (p Provider) IsDefault() bool { return p.Kind == proto.ProviderAnthropic }

// Local says Flockdeck runs p's server itself, on a loopback port.
func (p Provider) Local() bool {
	return p.Kind == proto.ProviderOllama || p.Kind == proto.ProviderMLXASM
}

// Address is where p's server is expected: the base URL of a service, or the
// loopback port Flockdeck runs its server on.
func (p Provider) Address() string {
	if p.Local() {
		return "http://127.0.0.1:" + strconv.Itoa(p.Port)
	}
	return p.BaseURL
}

// ModelsAt is the URL that lists the models of p's server at base.
func (p Provider) ModelsAt(base string) string {
	switch {
	case p.ModelsURL != "":
		return p.ModelsURL
	case p.Kind == proto.ProviderOllama:
		return base + "/api/tags"
	}
	return base + "/v1/models"
}

// View is p as clients see it, without its token.
func (p Provider) View() proto.Provider {
	return proto.Provider{
		ID: p.ID, Name: p.Name, Kind: p.Kind, BaseURL: p.Address(), Model: p.Model, ModelsURL: p.ModelsURL,
		Env: slices.Clone(p.Env), HasToken: p.Token != "",
		ContextLength: p.ContextLength, KVCacheType: p.KVCacheType, Parallel: p.Parallel,
		IdleTimeout: p.IdleTimeout, Port: p.Port,
		Program: p.Program, ModelPath: p.ModelPath, DraftPath: p.DraftPath, DraftCount: p.DraftCount,
		Backend: p.Backend, Q4: p.Q4, Threads: p.Threads,
	}
}

// Presets are what the user adds a provider from. No hosted service is
// named: any that speaks Anthropic's Messages API fits the second.
func Presets() []proto.ProviderPreset {
	return []proto.ProviderPreset{
		{ID: "ollama", Name: "Local (Ollama)", Provider: proto.Provider{
			Name: "Local (Ollama)", Kind: proto.ProviderOllama,
			ContextLength: DefaultContextLength, KVCacheType: DefaultKVCacheType, Parallel: DefaultParallel,
			IdleTimeout: DefaultIdleTimeout, Port: DefaultPort,
		}},
		{ID: "mlxasm", Name: "mlx-asm (local)", Unavailable: unavailableText(hostOS), Provider: proto.Provider{
			Name: "mlx-asm (local)", Kind: proto.ProviderMLXASM, Model: MLXASMModel,
			ContextLength: DefaultContextLength, DraftCount: DefaultDraftCount, Backend: DefaultBackend,
			IdleTimeout: DefaultIdleTimeout, Port: DefaultMLXASMPort,
		}},
		{ID: "service", Name: "Anthropic-compatible service", Provider: proto.Provider{
			Name: "Anthropic-compatible service", Kind: proto.ProviderCustom,
		}},
	}
}

// AccountVars is the variables a session on a provider other than Anthropic
// is started without: Claude Code's ways of signing in to Anthropic, custom
// headers included, as they often carry a key, so the real key never reaches
// that server.
func AccountVars() []string { return slices.Clone(proto.ProviderAccountEnv) }

// placeholderToken is sent when a provider has no token: Claude Code needs
// one to start without signing in, and a local server ignores it.
const placeholderToken = "flockdeck"

// ClaudeEnv is the environment p gives claude, with its server at base and
// model as the model every request asks for. p's own variables come last and
// replace what they name, which checkEnv keeps to tuning: none of them is in
// proto.ProviderReservedEnv. The default provider adds nothing.
func ClaudeEnv(p Provider, base, model string) []string {
	if p.IsDefault() {
		return nil
	}
	var env []string
	set := func(name, value string) {
		env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
		env = append(env, name+"="+value)
	}
	set(proto.ProviderBaseURLEnv, base)
	set(proto.ProviderTokenEnv, cmp.Or(p.Token, placeholderToken))
	// Every model Claude Code may ask for, or a background or subagent call
	// asks the server for a Claude model.
	for _, name := range []string{
		"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL", "ANTHROPIC_CUSTOM_MODEL_OPTION",
	} {
		set(name, model)
	}
	set("CLAUDE_CODE_ATTRIBUTION_HEADER", "0")
	set("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "1")
	set("CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS", "1")
	set("MAX_THINKING_TOKENS", "0")
	set("API_TIMEOUT_MS", "1800000")
	set("CLAUDE_CODE_MAX_OUTPUT_TOKENS", "16000")
	if p.Local() {
		set("CLAUDE_CODE_MAX_CONTEXT_TOKENS", strconv.Itoa(p.ContextLength))
	}
	for _, e := range p.Env {
		set(e.Name, e.Value)
	}
	return env
}

// SettingsEnv is ClaudeEnv as the env of claude's --settings file, with
// Claude Code's ways of signing in to Anthropic set empty. Claude Code puts
// a settings file's env over the process's, and --settings outranks the
// user's and the project's settings, so neither can send the session to
// another server or add an Anthropic key to it. The default provider adds
// nothing.
func SettingsEnv(p Provider, base, model string) map[string]string {
	if p.IsDefault() {
		return nil
	}
	env := map[string]string{}
	for _, name := range proto.ProviderAccountEnv {
		env[name] = ""
	}
	for _, kv := range ClaudeEnv(p, base, model) {
		name, value, _ := strings.Cut(kv, "=")
		env[name] = value
	}
	return env
}

// IsDefaultID says whether id names the built-in provider, as an empty id
// does.
func IsDefaultID(id string) bool { return id == "" || id == DefaultID }

// Choice is the provider and model named at one step of the selection order;
// either may be empty.
type Choice struct{ Provider, Model string }

// Choose is the provider and model a session runs on. The provider is the
// first named by the session, its role or its project, else Anthropic. The
// model is the session's when it names one. Otherwise a provider other than
// Anthropic runs its own model, since a role's or project's "opus" means
// nothing to its server, and Anthropic runs the role's, then the project's.
func Choose(find func(id string) (Provider, error), session, role, project Choice) (Provider, string, error) {
	p, err := find(cmp.Or(session.Provider, role.Provider, project.Provider, DefaultID))
	if err != nil {
		return Provider{}, "", err
	}
	switch {
	case session.Model != "":
		return p, session.Model, nil
	case !p.IsDefault():
		return p, p.Model, nil
	}
	return p, cmp.Or(role.Model, project.Model), nil
}

// NamedBy is the projects and roles that name the provider with id as
// theirs, as a person reads them.
func NamedBy(id string, projects []proto.Project, roles []proto.AgentRole) []string {
	var names []string
	for _, p := range projects {
		if p.Provider == id {
			names = append(names, "the project "+p.Name)
		}
	}
	for _, r := range roles {
		if r.Provider == id {
			names = append(names, "the role "+r.Name)
		}
	}
	return names
}

// ValidModel says whether a string can be a model's name, or is empty.
func ValidModel(m string) bool {
	return len(m) <= 100 && !strings.HasPrefix(m, "-") && strings.IndexFunc(m, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("-._:/[]@", c)
	}) < 0
}

const (
	maxName  = 40
	maxValue = 4 << 10
	maxEnv   = 50
)

// secretSuffixes mark a variable that holds a secret, which belongs in the
// token, the one value the API never returns. secretNames are others that
// may hold one.
var (
	secretSuffixes = []string{"_TOKEN", "_KEY", "_SECRET"}
	secretNames    = []string{"ANTHROPIC_CUSTOM_HEADERS"}
)

var kvCacheTypes = []string{"f16", "q8_0", "q4_0"}

// checked is p with its defaults filled in and its text trimmed, or why it
// cannot be kept.
func checked(p Provider) (Provider, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.Model = strings.TrimSpace(p.Model)
	p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	p.ModelsURL = strings.TrimSpace(p.ModelsURL)
	if p.Kind == proto.ProviderMLXASM {
		// The form asks for none: mlx-asm serves the one model.
		p.Model = cmp.Or(p.Model, MLXASMModel)
	}
	switch {
	case p.Name == "" || len(p.Name) > maxName || api.Hidden(p.Name, ""):
		return p, api.Errorf(proto.CodeInvalid, "a name is 1 to %d visible characters on one line", maxName)
	case p.Model == "":
		return p, api.Errorf(proto.CodeInvalid, "name the model the server runs")
	case !ValidModel(p.Model):
		return p, api.Errorf(proto.CodeInvalid, "that is not a model name")
	case !oneLine(p.Token):
		return p, api.Errorf(proto.CodeInvalid, "a token is one line of at most %d KB", maxValue>>10)
	case p.ModelsURL != "" && !webURL(p.ModelsURL):
		return p, api.Errorf(proto.CodeInvalid, "the models address must start with http:// or https://")
	}
	if err := checkEnv(p.Env); err != nil {
		return p, err
	}
	switch p.Kind {
	case proto.ProviderCustom:
		return p, checkService(p)
	case proto.ProviderOllama:
		return checkOllama(p)
	case proto.ProviderMLXASM:
		return checkMLXASM(p)
	}
	return p, api.Errorf(proto.CodeInvalid, "a provider is an Anthropic-compatible service, a local Ollama or an mlx-asm")
}

func checkService(p Provider) error {
	switch {
	case !webURL(p.BaseURL):
		return api.Errorf(proto.CodeInvalid, "the address must start with http:// or https://")
	case strings.HasSuffix(p.BaseURL, "/v1"):
		return api.Errorf(proto.CodeInvalid, "leave /v1 off the address: Claude Code adds it")
	}
	return nil
}

func checkOllama(p Provider) (Provider, error) {
	p.BaseURL = ""
	p.ContextLength = cmp.Or(p.ContextLength, DefaultContextLength)
	p.KVCacheType = cmp.Or(p.KVCacheType, DefaultKVCacheType)
	p.Parallel = cmp.Or(p.Parallel, DefaultParallel)
	p.IdleTimeout = cmp.Or(strings.TrimSpace(p.IdleTimeout), DefaultIdleTimeout)
	p.Port = cmp.Or(p.Port, DefaultPort)
	idle, err := time.ParseDuration(p.IdleTimeout)
	switch {
	case p.ContextLength < 2048 || p.ContextLength > 1<<20:
		return p, api.Errorf(proto.CodeInvalid, "the context length is 2048 to %d tokens", 1<<20)
	case !slices.Contains(kvCacheTypes, p.KVCacheType):
		return p, api.Errorf(proto.CodeInvalid, "the KV cache type is one of %s", strings.Join(kvCacheTypes, ", "))
	case p.Parallel < 1 || p.Parallel > 8:
		return p, api.Errorf(proto.CodeInvalid, "parallel requests are 1 to 8")
	case err != nil || idle < 0 || idle > 24*time.Hour:
		return p, api.Errorf(proto.CodeInvalid, "the idle timeout is a time such as 10m, at most 24h")
	case p.Port == ollamaAppPort:
		return p, api.Errorf(proto.CodeInvalid, "port %d is the Ollama app's own; choose another", ollamaAppPort)
	case p.Port < 1024 || p.Port > 65535:
		return p, api.Errorf(proto.CodeInvalid, "the port is 1024 to 65535")
	}
	return p, nil
}

// checkMLXASM checks an mlx-asm provider's settings and fills its defaults.
// Its files are only checked to be absolute paths here: whether they are
// there is checked as the server starts, so the status says.
func checkMLXASM(p Provider) (Provider, error) {
	p.BaseURL, p.ModelsURL, p.Token = "", "", ""
	p.Program = strings.TrimSpace(p.Program)
	p.ModelPath = strings.TrimSpace(p.ModelPath)
	p.DraftPath = strings.TrimSpace(p.DraftPath)
	p.Backend = cmp.Or(p.Backend, DefaultBackend)
	p.ContextLength = cmp.Or(p.ContextLength, DefaultContextLength)
	p.IdleTimeout = cmp.Or(strings.TrimSpace(p.IdleTimeout), DefaultIdleTimeout)
	p.Port = cmp.Or(p.Port, DefaultMLXASMPort)
	if p.DraftPath != "" {
		p.DraftCount = cmp.Or(p.DraftCount, DefaultDraftCount)
	} else {
		p.DraftCount = 0
	}
	idle, err := time.ParseDuration(p.IdleTimeout)
	mac := hostOS == "darwin"
	switch {
	case MLXASMUnavailable(hostOS) != nil:
		return p, api.Errorf(proto.CodeInvalid, "%s.", MLXASMUnavailable(hostOS).Error())
	case p.Program != "" && !localPath(p.Program):
		return p, api.Errorf(proto.CodeInvalid, "give the full path of the mlx-asm program, or leave it empty to find mlx-asm on PATH")
	case p.ModelPath == "":
		return p, api.Errorf(proto.CodeInvalid, "give the path of the model's GGUF file")
	case !ggufPath(p.ModelPath):
		return p, api.Errorf(proto.CodeInvalid, "the model is the full path of a .gguf file")
	case p.DraftPath != "" && !ggufPath(p.DraftPath):
		return p, api.Errorf(proto.CodeInvalid, "the draft model is the full path of a .gguf file")
	case p.DraftCount < 0 || p.DraftCount > maxDraftCount:
		return p, api.Errorf(proto.CodeInvalid, "draft tokens are 1 to %d", maxDraftCount)
	case !slices.Contains(backends, p.Backend):
		return p, api.Errorf(proto.CodeInvalid, "the backend is one of %s", strings.Join(backends, ", "))
	case p.Backend == "metal" && !mac:
		return p, api.Errorf(proto.CodeInvalid, "the metal backend runs on a Mac only; choose auto or asm")
	case p.Q4 && !mac:
		return p, api.Errorf(proto.CodeInvalid, "4-bit weights run on a Mac's GPU only; turn them off")
	case p.Q4 && p.Backend == "asm":
		return p, api.Errorf(proto.CodeInvalid, "4-bit weights run on the GPU; choose the auto or metal backend, or turn them off")
	case p.Threads < 0 || p.Threads > maxThreads:
		return p, api.Errorf(proto.CodeInvalid, "threads are 0 to %d, where 0 lets mlx-asm choose", maxThreads)
	case p.ContextLength < 2048 || p.ContextLength > 1<<20:
		return p, api.Errorf(proto.CodeInvalid, "the context length is 2048 to %d tokens", 1<<20)
	case err != nil || idle < 0 || idle > 24*time.Hour:
		return p, api.Errorf(proto.CodeInvalid, "the idle timeout is a time such as 10m, at most 24h")
	case p.Port < 1024 || p.Port > 65535:
		return p, api.Errorf(proto.CodeInvalid, "the port is 1024 to 65535")
	}
	return p, nil
}

// localPath says s is an absolute path on the machine, on one line.
func localPath(s string) bool {
	return oneLine(s) && len(s) <= 1024 && filepath.IsAbs(s)
}

// ggufPath says s is the absolute path of a GGUF file.
func ggufPath(s string) bool {
	return localPath(s) && strings.EqualFold(filepath.Ext(s), ".gguf")
}

// checkEnv keeps a provider's variables to Claude's own and the few others
// that tune a session on a local model, so a provider cannot set PATH or a
// loader's variable, keeps secrets in the token, and leaves where requests go
// and how they sign in to the address and token.
func checkEnv(env []proto.EnvPair) error {
	if len(env) > maxEnv {
		return api.Errorf(proto.CodeInvalid, "a provider sets at most %d variables", maxEnv)
	}
	seen := map[string]bool{}
	for _, e := range env {
		switch {
		case !keys.ValidName(e.Name) && !slices.Contains(proto.ProviderExtraEnv, e.Name):
			return api.Errorf(proto.CodeInvalid, "%s cannot be set: a variable starts with ANTHROPIC_ or CLAUDE_CODE_, or is one of %s", visible(e.Name), strings.Join(proto.ProviderExtraEnv, ", "))
		case slices.Contains(secretNames, e.Name) || slices.ContainsFunc(secretSuffixes, func(s string) bool { return strings.HasSuffix(e.Name, s) }):
			return api.Errorf(proto.CodeInvalid, "put the token in the Token field, not in %s", e.Name)
		case slices.Contains(proto.ProviderReservedEnv, e.Name):
			return api.Errorf(proto.CodeInvalid, "%s cannot be set: the address and Token fields say where requests go and how they sign in", e.Name)
		case seen[e.Name]:
			return api.Errorf(proto.CodeInvalid, "%s is set twice", e.Name)
		case e.Value == "" || !oneLine(e.Value):
			return api.Errorf(proto.CodeInvalid, "%s needs a value of one line, at most %d KB", e.Name, maxValue>>10)
		}
		seen[e.Name] = true
	}
	return nil
}

func oneLine(v string) bool {
	return len(v) <= maxValue && strings.IndexFunc(v, unicode.IsControl) < 0
}

// webURL says whether s is an http or https URL with a host, and with no
// user, query or fragment, which would show in errors and in the list.
func webURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil &&
		u.RawQuery == "" && !strings.ContainsAny(s, "?#")
}

// sameServer says whether b sends its requests, and so its token, where a
// does: the same kind, the same scheme, host and port for its address and for
// where it lists models, and the same variables. checkEnv already refuses
// those that move requests; comparing them all keeps a kept token from
// following any variable a later Claude Code reads for that.
func sameServer(a, b Provider) bool {
	origin := func(s string) string {
		u, err := url.Parse(s)
		if err != nil {
			return s
		}
		return u.Scheme + "://" + u.Host
	}
	return a.Kind == b.Kind && origin(a.Address()) == origin(b.Address()) &&
		origin(a.ModelsAt(a.Address())) == origin(b.ModelsAt(b.Address())) && slices.Equal(a.Env, b.Env)
}

// visible quotes a name the user typed, so an invisible character shows.
func visible(s string) string { return fmt.Sprintf("%q", api.Clip(s, 80)) }
