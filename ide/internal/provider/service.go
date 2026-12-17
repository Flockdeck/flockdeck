package provider

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Runtime makes a provider's server ready for the sessions that run on it.
type Runtime interface {
	// Prepare makes the provider's server ready for model, or for p's own
	// when it is "", and returns the base URL claude should use.
	Prepare(ctx context.Context, p Provider, model string) (baseURL string, err error)
	// Release tells the runtime one session on p has ended.
	Release(p Provider)
}

// Server is a runtime that runs the provider's server itself, so it has a
// status.
type Server interface {
	Runtime
	// Status is where p's server is now.
	Status(p Provider) proto.ProviderStatus
	// Forget says p was removed, or is of another kind now: its server stops
	// once no session uses it, and nothing of it is kept.
	Forget(p Provider)
}

// Downloader is a server that can also download the provider's model.
type Downloader interface {
	Server
	// Download starts downloading p's model and returns once it has
	// started; the status says how it goes.
	Download(p Provider) error
	// CancelDownload ends the download of p's model under way.
	CancelDownload(p Provider) error
}

// Store keeps the providers the user added.
type Store interface {
	Load() ([]Provider, error)
	Save([]Provider) error
}

// ErrTokenRefused is a server that answered but would not take the token.
var ErrTokenRefused = errors.New("the token was refused")

// Probe talks to a provider's server.
type Probe interface {
	// Reach checks, within a short time, that url answers. A server that
	// refuses token is ErrTokenRefused.
	Reach(ctx context.Context, url, token string) error
	// Models is the model ids the list at url names.
	Models(ctx context.Context, url, token string) ([]string, error)
}

const maxProviders = 50

// Service holds the providers and runs their servers through their kind's
// runtime.
type Service struct {
	store    Store
	probe    Probe
	runtimes map[proto.ProviderKind]Runtime
	namedBy  func(id string) []string

	mu   sync.Mutex
	list []Provider // the user's, without the built-in one
}

// Options configures a Service.
type Options struct {
	Store Store
	Probe Probe
	// Ollama and MLXASM run the servers of those kinds of provider; a
	// service's server is only checked for an answer.
	Ollama Runtime
	MLXASM Runtime
	// NamedBy is what names the provider with id as its own, such as "the
	// project orchard", which keeps it from being removed. It may be nil.
	NamedBy func(id string) []string
}

// New reads the providers in the store.
func New(o Options) (*Service, error) {
	list, err := o.Store.Load()
	if err != nil {
		return nil, err
	}
	if o.NamedBy == nil {
		o.NamedBy = func(string) []string { return nil }
	}
	return &Service{
		store: o.Store, probe: o.Probe, list: list, namedBy: o.NamedBy,
		runtimes: map[proto.ProviderKind]Runtime{
			proto.ProviderCustom: reachable{o.Probe},
			proto.ProviderOllama: o.Ollama,
			proto.ProviderMLXASM: o.MLXASM,
		},
	}, nil
}

// List is every provider, the built-in one first, and the presets to add one
// from.
func (s *Service) List() proto.ProviderList {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := proto.ProviderList{Providers: []proto.Provider{Anthropic().View()}, Presets: Presets()}
	for _, p := range s.list {
		out.Providers = append(out.Providers, p.View())
	}
	return out
}

// Find is the provider with id; an empty id is the built-in one.
func (s *Service) Find(id string) (Provider, error) {
	if IsDefaultID(id) {
		return Anthropic(), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return Provider{}, api.Errorf(proto.CodeNotFound, "that provider is gone; choose another")
	}
	return s.list[i], nil
}

// Lookup is the provider with this id, or failing that this name, as a
// session asking for a helper may name it.
func (s *Service) Lookup(idOrName string) (Provider, error) {
	if strings.EqualFold(idOrName, Anthropic().Name) {
		return Anthropic(), nil
	}
	if p, err := s.Find(idOrName); err == nil {
		return p, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(p Provider) bool { return strings.EqualFold(p.Name, idOrName) })
	if i < 0 {
		return Provider{}, api.Errorf(proto.CodeNotFound, "there is no provider %q", idOrName)
	}
	return s.list[i], nil
}

func (s *Service) index(id string) int {
	return slices.IndexFunc(s.list, func(p Provider) bool { return p.ID == id })
}

// Set adds the provider in params, when it has no id, or changes the one with
// its id. An empty token keeps the one kept, unless ClearToken or the change
// sends requests to another server: the token was given for the old one.
func (s *Service) Set(params proto.ProviderSetParams) (Provider, error) {
	v := params.Provider
	if IsDefaultID(v.ID) && v.ID != "" {
		return Provider{}, api.Errorf(proto.CodeInvalid, "the Anthropic provider cannot be changed")
	}
	p, err := checked(Provider{
		ID: v.ID, Name: v.Name, Kind: v.Kind, BaseURL: v.BaseURL, Token: strings.TrimSpace(params.Token), Model: v.Model,
		ModelsURL: v.ModelsURL, Env: v.Env, ContextLength: v.ContextLength, KVCacheType: v.KVCacheType,
		Parallel: v.Parallel, IdleTimeout: v.IdleTimeout, Port: v.Port,
	})
	if err != nil {
		return Provider{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.Clone(s.list)
	var was Provider
	if strings.EqualFold(p.Name, Anthropic().Name) || slices.ContainsFunc(list, func(other Provider) bool {
		return other.ID != p.ID && strings.EqualFold(other.Name, p.Name)
	}) {
		return Provider{}, api.Errorf(proto.CodeConflict, "a provider with that name already exists")
	}
	switch i := s.index(p.ID); {
	case p.ID == "":
		if len(list) >= maxProviders {
			return Provider{}, api.Errorf(proto.CodeInvalid, "there are too many providers")
		}
		p.ID = id.New(8)
		list = append(list, p)
	case i < 0:
		return Provider{}, api.Errorf(proto.CodeNotFound, "that provider is gone")
	default:
		was = list[i]
		if p.Token == "" && !params.ClearToken && sameServer(was, p) {
			p.Token = was.Token
		}
		list[i] = p
	}
	if err := s.save(list); err != nil {
		return Provider{}, err
	}
	if was.ID != "" && was.Kind != p.Kind {
		s.forget(was)
	}
	return p, nil
}

// Remove forgets a provider no project or role names. Sessions running on
// it keep running.
func (s *Service) Remove(id string) (Provider, error) {
	names := s.namedBy(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return Provider{}, api.Errorf(proto.CodeNotFound, "that provider is gone")
	}
	gone := s.list[i]
	if len(names) > 0 {
		them := "them"
		if len(names) == 1 {
			them = "it"
		}
		return Provider{}, api.Errorf(proto.CodeConflict, "%s is used by %s. Choose another provider for %s first.", gone.Name, joinNames(names), them)
	}
	if err := s.save(slices.Delete(slices.Clone(s.list), i, i+1)); err != nil {
		return Provider{}, err
	}
	s.forget(gone)
	return gone, nil
}

// forget lets p's server go, for a provider removed or of another kind now.
func (s *Service) forget(p Provider) {
	if server, ok := s.runtimes[p.Kind].(Server); ok {
		server.Forget(p)
	}
}

// joinNames is "a", "a and b" or "a, b and c".
func joinNames(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// save writes list and keeps it only if that worked. The caller holds s.mu.
func (s *Service) save(list []Provider) error {
	if err := s.store.Save(list); err != nil {
		return err
	}
	s.list = list
	return nil
}

// Prepare makes p's server ready for one more session on model, or on p's
// own when it is "", and returns the base URL claude is to use. The built-in
// provider needs nothing.
func (s *Service) Prepare(ctx context.Context, p Provider, model string) (string, error) {
	r := s.runtimes[p.Kind]
	if r == nil {
		return "", nil
	}
	return r.Prepare(ctx, p, model)
}

// Release says one session on p has ended.
func (s *Service) Release(p Provider) {
	if r := s.runtimes[p.Kind]; r != nil {
		r.Release(p)
	}
}

// Test makes the provider with id ready as a session would, and lets it go.
// A refusal says what fixes it, then to test again, as a session start says
// to start again.
func (s *Service) Test(ctx context.Context, id string) error {
	p, err := s.Find(id)
	if err != nil {
		return err
	}
	if _, err := s.Prepare(ctx, p, ""); err != nil {
		if refused := (*Refusal)(nil); errors.As(err, &refused) {
			return refused.Message("test it again")
		}
		return err
	}
	s.Release(p)
	return nil
}

// Status is where the server Flockdeck runs for the provider with id is. A
// provider whose server Flockdeck does not run has no state.
func (s *Service) Status(id string) (proto.ProviderStatus, error) {
	p, err := s.Find(id)
	if err != nil {
		return proto.ProviderStatus{}, err
	}
	if server, ok := s.runtimes[p.Kind].(Server); ok {
		st := server.Status(p)
		st.ID = p.ID
		return st, nil
	}
	return proto.ProviderStatus{ID: p.ID}, nil
}

// Download starts downloading the model of the provider with id, whose
// server Flockdeck runs.
func (s *Service) Download(id string) error {
	p, err := s.Find(id)
	if err != nil {
		return err
	}
	server, err := s.downloader(p)
	if err != nil {
		return err
	}
	return server.Download(p)
}

// CancelDownload ends the download of the model of the provider with id.
func (s *Service) CancelDownload(id string) error {
	p, err := s.Find(id)
	if err != nil {
		return err
	}
	server, err := s.downloader(p)
	if err != nil {
		return err
	}
	return server.CancelDownload(p)
}

// downloader is the runtime that downloads p's model, or why there is none.
func (s *Service) downloader(p Provider) (Downloader, error) {
	if server, ok := s.runtimes[p.Kind].(Downloader); ok {
		return server, nil
	}
	if p.Local() {
		return nil, api.Errorf(proto.CodeInvalid, "%s runs the model file it was given; Flockdeck downloads none for it", p.Name)
	}
	return nil, api.Errorf(proto.CodeInvalid, "%s's models are downloaded on its own server", p.Name)
}

// Models is the model ids the server of the provider with id lists. The
// built-in provider's are chosen by name.
func (s *Service) Models(ctx context.Context, id string) ([]string, error) {
	p, err := s.Find(id)
	if err != nil || p.IsDefault() {
		return []string{}, err
	}
	models, err := s.probe.Models(ctx, p.ModelsAt(p.Address()), p.Token)
	if err != nil {
		return nil, unreachable(p, err)
	}
	return models, nil
}

// reachable is the runtime of a service someone else runs: it is only asked
// whether it answers.
type reachable struct{ probe Probe }

func (r reachable) Prepare(ctx context.Context, p Provider, _ string) (string, error) {
	if err := r.probe.Reach(ctx, p.ModelsAt(p.BaseURL), p.Token); err != nil {
		return "", unreachable(p, err)
	}
	return p.BaseURL, nil
}

func (reachable) Release(Provider) {}

// unreachable is what a session start or a test says when p's server did
// not answer as it should.
func unreachable(p Provider, err error) error {
	if errors.Is(err, ErrTokenRefused) {
		return api.Errorf(proto.CodeUnavailable, "%s refused the token. Check it in Settings > Providers.", p.Name)
	}
	return &proto.Error{
		Code:    proto.CodeUnavailable,
		Message: p.Name + " is not reachable at " + p.Address() + ". Check that its server is running.",
		Detail:  err.Error(),
	}
}
