package mlxasm

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/provider"
)

// defaultIdleTimeout is provider.DefaultIdleTimeout as a duration.
var defaultIdleTimeout = func() time.Duration {
	d, err := time.ParseDuration(provider.DefaultIdleTimeout)
	if err != nil {
		panic(err)
	}
	return d
}()

// Spec is the part of an mlx-asm provider this package reads.
type Spec struct {
	// ID names the provider. Sessions on the same ID share one server.
	ID string
	// Program is the mlx-asm program's path, or "" to find it on PATH.
	Program string
	// ModelPath is the model's GGUF file, and DraftPath the draft model's
	// for speculative decoding, or "" for none.
	ModelPath  string
	DraftPath  string
	DraftCount int
	// Backend is auto, metal or asm.
	Backend       string
	Q4            bool
	ContextLength int
	// Threads is 0 to let mlx-asm choose.
	Threads     int
	IdleTimeout time.Duration
	Port        int
}

// SpecOf is the part of an mlx-asm provider the runtime reads. The provider
// was checked when it was kept, so its idle timeout parses.
func SpecOf(p provider.Provider) Spec {
	idle, _ := time.ParseDuration(p.IdleTimeout)
	return Spec{
		ID: p.ID, Program: p.Program, ModelPath: p.ModelPath, DraftPath: p.DraftPath, DraftCount: p.DraftCount,
		Backend: p.Backend, Q4: p.Q4, ContextLength: p.ContextLength, Threads: p.Threads, IdleTimeout: idle, Port: p.Port,
	}
}

// Key names the provider.
func (s Spec) Key() string { return s.ID }

// Filled is the spec with its zero settings given the provider's defaults.
func (s Spec) Filled() Spec {
	if s.ContextLength <= 0 {
		s.ContextLength = provider.DefaultContextLength
	}
	if s.Backend == "" {
		s.Backend = provider.DefaultBackend
	}
	if s.DraftPath != "" && s.DraftCount <= 0 {
		s.DraftCount = provider.DefaultDraftCount
	}
	if s.IdleTimeout <= 0 {
		s.IdleTimeout = defaultIdleTimeout
	}
	if s.Port <= 0 {
		s.Port = provider.DefaultMLXASMPort
	}
	return s
}

// Check says why the spec cannot be run, or nil.
func (s Spec) Check() error {
	switch {
	case s.ID == "":
		return errors.New("the mlx-asm provider has no id")
	case strings.TrimSpace(s.ModelPath) == "":
		return fmt.Errorf("the mlx-asm provider %s names no model file", s.ID)
	case s.Port > 65535:
		return fmt.Errorf("port %d is not a port", s.Port)
	}
	return nil
}

// ListenPort is the loopback port the server listens on.
func (s Spec) ListenPort() int { return s.Port }

// Idle is how long the server outlives its last session.
func (s Spec) Idle() time.Duration { return s.IdleTimeout }

// SameServer says a server started for s can serve o: every setting is
// one mlx-asm takes as it starts.
func (s Spec) SameServer(o Spec) bool { return s == o }

// backend is the backend mlx-asm is started with on a machine with system
// goos: auto is metal on a Mac and asm elsewhere.
func (s Spec) backend(goos string) string {
	if s.Backend != "auto" && s.Backend != "" {
		return s.Backend
	}
	if goos == "darwin" {
		return "metal"
	}
	return "asm"
}

// args are mlx-asm's arguments for serving s on its loopback port only: it
// listens on every address unless given one.
func (s Spec) args(goos string) []string {
	args := []string{
		s.ModelPath, "--serve", "--host", "127.0.0.1", "--port", strconv.Itoa(s.Port),
		"--ctx", strconv.Itoa(s.ContextLength), "--backend", s.backend(goos),
	}
	if s.DraftPath != "" {
		args = append(args, "--draft", s.DraftPath, "--draft-n", strconv.Itoa(s.DraftCount))
	}
	if s.Threads > 0 {
		args = append(args, "--threads", strconv.Itoa(s.Threads))
	}
	return args
}

// q4Var turns on mlx-asm's 4-bit weights.
const q4Var = "MLXASM_TARGET_Q4"

// env is base with MLXASM_TARGET_Q4 set as s asks, on a Mac, and taken out
// otherwise, so the machine's own environment does not choose it.
func (s Spec) env(base []string, goos string) []string {
	env := slices.DeleteFunc(slices.Clone(base), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return name == q4Var || goos == "windows" && strings.EqualFold(name, q4Var)
	})
	if s.Q4 && goos == "darwin" {
		env = append(env, q4Var+"=1")
	}
	return env
}
