package mlxasm

import (
	"context"
	"errors"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/provider/localserver"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Providers is a Runtime as provider.Server: it runs the servers of the
// machine's mlx-asm providers.
type Providers struct{ rt *Runtime }

// ForProviders returns a runtime for providers, made with opts. changed, if
// set, hears each change of a provider's status, as the API carries it.
func ForProviders(opts Options, changed func(proto.ProviderStatus)) *Providers {
	if changed != nil {
		opts.Changed = func(id string, s localserver.Status) { changed(s.View(id)) }
	}
	return &Providers{rt: New(opts)}
}

// Prepare starts p's server, or says why it cannot. mlx-asm serves its one
// model whatever a request names, so model changes nothing.
func (a *Providers) Prepare(ctx context.Context, p provider.Provider, _ string) (string, error) {
	base, err := a.rt.Prepare(ctx, SpecOf(p))
	if err == nil {
		return base, nil
	}
	if r := (*refusal)(nil); errors.As(err, &r) {
		return "", &r.Refusal
	}
	reason, _ := kind{}.Explain(err)
	return "", &proto.Error{Code: proto.CodeUnavailable, Message: reason}
}

// Release says one session on p has ended.
func (a *Providers) Release(p provider.Provider) { a.rt.Release(SpecOf(p)) }

// Status is where p's server is.
func (a *Providers) Status(p provider.Provider) proto.ProviderStatus {
	return a.rt.Status(p.ID).View(p.ID)
}

// Forget lets go of p's server once no session uses it.
func (a *Providers) Forget(p provider.Provider) { a.rt.Forget(p.ID) }

// Close stops every server, for the host's shutdown.
func (a *Providers) Close() { a.rt.Close() }
