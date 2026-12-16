package ollama

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/provider/localserver"
)

// hold takes the provider's start lock, as a start does, until release.
func (r *Runtime) hold(ctx context.Context, spec Spec) (release func(), err error) {
	return r.ls.Hold(ctx, spec)
}

// running is the provider's server process, or nil when none runs.
func (r *Runtime) running(id string) *localserver.Process { return r.ls.Running(id) }
