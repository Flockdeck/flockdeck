package claude

import (
	"context"
	"errors"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Providers is what sessions need of the providers.
type Providers interface {
	Find(id string) (provider.Provider, error)
	// Prepare makes p's server ready for one more session on model, or on
	// p's own when it is "", and returns the base URL claude is to use. It is
	// called without the manager's lock.
	Prepare(ctx context.Context, p provider.Provider, model string) (string, error)
	// Release says one session on p has ended. It is called with the
	// manager locked and must not call back into it.
	Release(p provider.Provider)
}

// onProvider is the provider a launch runs on. prepared says its server was
// made ready for the launch, which must then release it once.
type onProvider struct {
	p        provider.Provider
	base     string
	prepared bool
}

// env is what the provider adds to claude's environment for model.
func (o onProvider) env(model string) []string { return provider.ClaudeEnv(o.p, o.base, model) }

// settingsEnv is the same for claude's --settings file.
func (o onProvider) settingsEnv(model string) map[string]string {
	return provider.SettingsEnv(o.p, o.base, model)
}

// findProvider is the provider with id; with no providers, only Anthropic.
func (m *Manager) findProvider(id string) (provider.Provider, error) {
	if m.o.Providers != nil {
		return m.o.Providers.Find(id)
	}
	if provider.IsDefaultID(id) {
		return provider.Anthropic(), nil
	}
	return provider.Provider{}, errNoProviders
}

var errNoProviders = &proto.Error{Code: proto.CodeInvalid, Message: "this Flockdeck has no providers"}

// What a refusal the user can fix says to do once it is fixed, by what the
// launch was for.
const (
	againStart = "start the session again"
	againMove  = "move the session again"
)

// readyProvider makes the server of the provider with id ready for a launch
// on model, which a session may name in place of the provider's own: the
// server then checks and loads that one. A server that cannot be made ready
// refuses the launch with its reason, and one the user can fix ends with
// again: what to do once it is fixed.
func (m *Manager) readyProvider(ctx context.Context, id, model, again string) (onProvider, error) {
	p, err := m.findProvider(id)
	if err != nil {
		return onProvider{}, err
	}
	if p.IsDefault() || m.o.Providers == nil {
		return onProvider{p: p}, nil
	}
	base, err := m.o.Providers.Prepare(ctx, p, model)
	if err != nil {
		var refused *provider.Refusal
		if errors.As(err, &refused) {
			return onProvider{}, refused.Message(again)
		}
		var coded *proto.Error
		if errors.As(err, &coded) {
			return onProvider{}, err
		}
		return onProvider{}, &proto.Error{Code: proto.CodeUnavailable, Message: p.Name + " could not be made ready", Detail: err.Error()}
	}
	return onProvider{p: p, base: base, prepared: true}, nil
}

// letGo releases a provider a launch was readied on.
func (m *Manager) letGo(o onProvider) {
	if o.prepared {
		m.o.Providers.Release(o.p)
	}
}

// releaseHeld releases the provider of a session's launch that has ended.
// The caller holds m.mu.
func (m *Manager) releaseHeld(s *session) {
	m.letGo(s.held)
	s.held = onProvider{}
}

// projectChoice is what a project's sessions run on when nothing else is
// named.
func (m *Manager) projectChoice(projectID string) provider.Choice {
	project, err := m.o.Projects.Get(projectID)
	if err != nil {
		return provider.Choice{}
	}
	return provider.Choice{Provider: project.Provider, Model: project.Model}
}

// projectDefault is the provider and model of a session on its project's
// defaults, as a resumed conversation with no session runs.
func (m *Manager) projectDefault(projectID string) (string, string, error) {
	p, model, err := provider.Choose(m.findProvider, provider.Choice{}, provider.Choice{}, m.projectChoice(projectID))
	return p.ID, model, err
}
