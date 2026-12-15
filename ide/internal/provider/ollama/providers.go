package ollama

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log"
	"sync"
	"time"

	hostapi "github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Providers is a Runtime as provider.Server: it runs the servers of the
// host's Ollama providers.
type Providers struct {
	rt  *Runtime
	log *log.Logger
	// Downloads run on ctx, which Close cancels, and not on the request
	// that started them: a download outlives the click.
	ctx    context.Context
	cancel context.CancelFunc

	mu sync.Mutex
	// pulling has a channel per download running, closed when it ends.
	pulling map[string]chan struct{}
}

// ForProviders returns a runtime for providers, made with opts. changed, if
// set, hears each change of a provider's status, as the API carries it. A
// nil logger discards.
func ForProviders(opts Options, changed func(proto.ProviderStatus), logger *log.Logger) *Providers {
	if changed != nil {
		opts.Changed = func(id string, s Status) { changed(view(id, s)) }
	}
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Providers{rt: New(opts), log: logger, ctx: ctx, cancel: cancel, pulling: map[string]chan struct{}{}}
}

// SpecOf is the part of an Ollama provider the runtime reads. The provider
// was checked when it was kept, so its idle timeout parses.
func SpecOf(p provider.Provider) Spec {
	idle, _ := time.ParseDuration(p.IdleTimeout)
	return Spec{
		ID: p.ID, Model: p.Model, ContextLength: p.ContextLength, KVCacheType: p.KVCacheType,
		Parallel: p.Parallel, IdleTimeout: idle, Port: p.Port,
	}
}

// Prepare starts p's server and loads model, or p's own when it is "", or
// says why it cannot.
func (a *Providers) Prepare(ctx context.Context, p provider.Provider, model string) (string, error) {
	spec := SpecOf(p)
	spec.Model = cmp.Or(model, p.Model)
	base, err := a.rt.Prepare(ctx, spec)
	if err != nil {
		return "", refusal(p, spec.Model, err)
	}
	return base, nil
}

// Release says one session on p has ended.
func (a *Providers) Release(p provider.Provider) { a.rt.Release(SpecOf(p)) }

// Status is where p's server is.
func (a *Providers) Status(p provider.Provider) proto.ProviderStatus {
	return view(p.ID, a.rt.Status(p.ID))
}

// Download starts downloading p's model and returns; the status says how it
// goes. A second click while one runs is refused.
func (a *Providers) Download(p provider.Provider) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pulling[p.ID] != nil {
		return hostapi.Errorf(proto.CodeConflict, "%s is already being downloaded", p.Model)
	}
	done := make(chan struct{})
	a.pulling[p.ID] = done
	go func() {
		defer guard.Recover("pulling a model")
		defer func() {
			a.mu.Lock()
			delete(a.pulling, p.ID)
			a.mu.Unlock()
			close(done)
		}()
		if err := a.rt.Pull(a.ctx, SpecOf(p), nil); err != nil {
			a.log.Printf("ollama: downloading %s for %s: %v", p.Model, p.Name, err)
		}
	}()
	return nil
}

// CancelDownload ends the download of p's model under way.
func (a *Providers) CancelDownload(p provider.Provider) error {
	if err := a.rt.CancelPull(p.ID); errors.Is(err, ErrNotDownloading) {
		return hostapi.Errorf(proto.CodeConflict, "%s is not being downloaded", p.Model)
	} else if err != nil {
		return err
	}
	return nil
}

// downloadDone is closed when the download of the provider with id ends, or
// is nil when none is running.
func (a *Providers) downloadDone(id string) <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pulling[id]
}

// Close ends downloads and stops every server, for the host's shutdown.
func (a *Providers) Close() {
	a.cancel()
	a.rt.Close()
}

// refusal is what a session start says when p's server cannot be made ready
// for model.
func refusal(p provider.Provider, model string, err error) error {
	switch {
	// The caller says what to do once each is fixed (see provider.Refusal).
	case errors.Is(err, ErrNotInstalled):
		return &provider.Refusal{Why: "Ollama is not installed on this machine", Fix: "Get it from ollama.com"}
	case errors.Is(err, ErrDownloading):
		return &provider.Refusal{Why: p.Model + " is being downloaded", Fix: "Wait for the download to finish"}
	case errors.Is(err, ErrModelMissing) && !sameModel(model, p.Model):
		// The Providers page downloads only the provider's own model.
		return &provider.Refusal{Why: model + " is not downloaded", Fix: "Download it with ollama pull " + model + ", or choose " + p.Model}
	case errors.Is(err, ErrModelMissing):
		return &provider.Refusal{Why: p.Model + " is not downloaded", Fix: "Download it on the Providers page in Settings"}
	}
	return &proto.Error{Code: proto.CodeUnavailable, Message: explain(err)}
}

// view is a status as the API carries it.
func view(id string, s Status) proto.ProviderStatus {
	return proto.ProviderStatus{
		ID: id, State: proto.ProviderState(s.State), VRAM: int64(s.VRAM), Reason: s.Reason, Code: proto.ProviderCode(s.Code), Warning: s.Warning,
		Completed: s.Completed, Total: s.Total,
	}
}
