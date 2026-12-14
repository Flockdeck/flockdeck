package ollama

import "errors"

// State is where a provider's server is in its life.
type State string

const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Loading  State = "loading"
	Ready    State = "ready"
	// Refused means the last Prepare failed; Reason says why.
	Refused State = "refused"
)

// Status is what the UI shows for a provider.
type Status struct {
	State State
	// VRAM is the GPU memory the loaded model uses, in bytes, when Ready.
	VRAM uint64
	// Reason is why the server was refused.
	Reason string
	// Warning is something the user should know that did not stop the
	// server, such as the Ollama app having a model of its own loaded.
	Warning string
}

// Errors Prepare returns that the caller may act on.
var (
	ErrNotInstalled = errors.New("Ollama is not installed")
	// ErrModelMissing means the model must be downloaded with Pull first.
	ErrModelMissing = errors.New("the model is not downloaded")
	ErrNoGPUFit     = errors.New("This model doesn't fit in GPU memory at this context length")
	ErrLowMemory    = errors.New("not enough free memory to load a model")
)
