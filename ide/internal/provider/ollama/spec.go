package ollama

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/provider/localserver"
)

// defaultIdleTimeout is provider.DefaultIdleTimeout as a duration. The
// provider package keeps every default of an Ollama provider.
var defaultIdleTimeout = func() time.Duration {
	d, err := time.ParseDuration(provider.DefaultIdleTimeout)
	if err != nil {
		panic(err)
	}
	return d
}()

// Spec is the part of an Ollama provider this package reads.
type Spec struct {
	// ID names the provider. Sessions on the same ID share one server.
	ID    string
	Model string
	// ContextLength is in tokens.
	ContextLength int
	KVCacheType   string
	// Parallel is how many requests the server answers at once. Each one
	// needs its own KV cache, so 1 is the safe default and helpers queue.
	Parallel int
	// IdleTimeout is how long the server outlives the last session, and how
	// long Ollama keeps the model loaded between requests.
	IdleTimeout time.Duration
	Port        int
}

// withDefaults fills the zero settings with the provider's defaults, for a
// spec made without a checked provider.
func (s Spec) withDefaults() Spec {
	if s.ContextLength <= 0 {
		s.ContextLength = provider.DefaultContextLength
	}
	if s.KVCacheType == "" {
		s.KVCacheType = provider.DefaultKVCacheType
	}
	if s.Parallel <= 0 {
		s.Parallel = provider.DefaultParallel
	}
	if s.IdleTimeout <= 0 {
		s.IdleTimeout = defaultIdleTimeout
	}
	if s.Port <= 0 {
		s.Port = provider.DefaultPort
	}
	return s
}

func (s Spec) validate() error {
	if s.ID == "" {
		return fmt.Errorf("the Ollama provider has no id")
	}
	if strings.TrimSpace(s.Model) == "" {
		return fmt.Errorf("the Ollama provider %s names no model", s.ID)
	}
	if s.Port > 65535 {
		return fmt.Errorf("port %d is not a port", s.Port)
	}
	return nil
}

func (s Spec) hostPort() string { return "127.0.0.1:" + strconv.Itoa(s.Port) }

// baseURL is what `claude` is given as ANTHROPIC_BASE_URL.
func (s Spec) baseURL() string { return localserver.BaseURL(s.Port) }

// The spec as localserver reads it.
func (s Spec) Key() string            { return s.ID }
func (s Spec) Filled() Spec           { return s.withDefaults() }
func (s Spec) Check() error           { return s.validate() }
func (s Spec) ListenPort() int        { return s.Port }
func (s Spec) Idle() time.Duration    { return s.IdleTimeout }
func (s Spec) SameServer(o Spec) bool { return s.sameServer(o) }

// serverSettings are the variables Flockdeck sets on `ollama serve`. Every
// other variable of the host's environment passes through, so OLLAMA_MODELS
// still names the folder the Ollama app pulls into.
func (s Spec) serverSettings() [][2]string {
	return [][2]string{
		{"OLLAMA_HOST", s.hostPort()},
		{"OLLAMA_CONTEXT_LENGTH", strconv.Itoa(s.ContextLength)},
		{"OLLAMA_FLASH_ATTENTION", "1"},
		{"OLLAMA_KV_CACHE_TYPE", s.KVCacheType},
		{"OLLAMA_NUM_PARALLEL", strconv.Itoa(s.Parallel)},
		{"OLLAMA_MAX_LOADED_MODELS", "1"},
		{"OLLAMA_KEEP_ALIVE", s.IdleTimeout.String()},
	}
}

// serverEnv is base with the spec's server settings in place of any the
// host's environment already had.
func (s Spec) serverEnv(base []string) []string {
	settings := s.serverSettings()
	ours := make(map[string]bool, len(settings))
	for _, kv := range settings {
		ours[envKey(kv[0])] = true
	}
	env := make([]string, 0, len(base)+len(settings))
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		if !ours[envKey(name)] {
			env = append(env, kv)
		}
	}
	for _, kv := range settings {
		env = append(env, kv[0]+"="+kv[1])
	}
	return env
}

// envKey is how a variable's name compares: Windows ignores case.
func envKey(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// sameServer reports whether two specs ask for the same server settings, so
// a running server can serve both.
func (s Spec) sameServer(o Spec) bool {
	return s.Model == o.Model && s.ContextLength == o.ContextLength && s.KVCacheType == o.KVCacheType &&
		s.Parallel == o.Parallel && s.IdleTimeout == o.IdleTimeout && s.Port == o.Port
}
