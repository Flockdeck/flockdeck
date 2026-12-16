package localserver

import "github.com/jmwri/flockdeck/ide/proto"

// State is where a provider's server is in its life.
type State string

const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Loading  State = "loading"
	Ready    State = "ready"
	// Downloading means a model is being fetched; Completed and Total say
	// how far it has got.
	Downloading State = "downloading"
	// Refused means the last Prepare failed; Reason says why.
	Refused State = "refused"
)

// Status is what the UI shows for a provider.
type Status struct {
	State State
	// VRAM is the GPU memory the loaded model uses, in bytes, when Ready
	// and known.
	VRAM uint64
	// Reason is why the server was refused, and Code which of the reasons
	// the UI acts on it is.
	Reason string
	Code   Code
	// Warning is something the user should know that did not stop the
	// server.
	Warning string
	// Completed and Total are the bytes of the current download step, while
	// Downloading; zero for a step with no size.
	Completed, Total int64
}

// Code says which refusal a Refused status is, for the reasons the UI
// offers a next step for. Each kind of server names its own.
type Code string

// View is the provider id's status as the API carries it.
func (s Status) View(id string) proto.ProviderStatus {
	return proto.ProviderStatus{
		ID: id, State: proto.ProviderState(s.State), VRAM: int64(s.VRAM), Reason: s.Reason, Code: proto.ProviderCode(s.Code), Warning: s.Warning,
		Completed: s.Completed, Total: s.Total,
	}
}
