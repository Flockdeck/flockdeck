package ollama

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	hostapi "github.com/jmwri/flockdeck/ide/internal/api"
)

// State is where a provider's server is in its life.
type State string

const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Loading  State = "loading"
	Ready    State = "ready"
	// Downloading means Pull is fetching the model; Completed and Total
	// say how far it has got.
	Downloading State = "downloading"
	// Refused means the last Prepare failed; Reason says why.
	Refused State = "refused"
)

// Status is what the UI shows for a provider.
type Status struct {
	State State
	// VRAM is the GPU memory the loaded model uses, in bytes, when Ready.
	VRAM uint64
	// Reason is why the server was refused, and Code which of the reasons
	// the UI acts on it is.
	Reason string
	Code   Code
	// Warning is something the user should know that did not stop the
	// server, such as the Ollama app having a model of its own loaded.
	Warning string
	// Completed and Total are the bytes of the current download step, while
	// Downloading; zero for a step with no size.
	Completed, Total int64
}

// Code says which refusal a Refused status is, for the reasons the UI
// offers a next step for. Other refusals have none.
type Code string

const (
	CodeNotInstalled Code = "not_installed"
	CodeModelMissing Code = "model_missing"
	CodeNoGPUFit     Code = "no_gpu_fit"
	CodeLowMemory    Code = "low_memory"
	CodePullFailed   Code = "pull_failed"
)

// codeOf is the code of a refusal for err.
func codeOf(err error) Code {
	for _, c := range []struct {
		err  error
		code Code
	}{{ErrNotInstalled, CodeNotInstalled}, {ErrModelMissing, CodeModelMissing}, {ErrNoGPUFit, CodeNoGPUFit}, {ErrTooBig, CodeNoGPUFit}, {ErrLowMemory, CodeLowMemory}} {
		if errors.Is(err, c.err) {
			return c.code
		}
	}
	return ""
}

// explain is err as the UI says it: what went wrong, then what fixes it, for
// the refusals the user can fix. Go's own errors, which name no fix here, are
// said in plain words by hostapi.Plain.
func explain(err error) string {
	text := hostapi.Plain(err)
	if r, n := utf8.DecodeRuneInString(text); n > 0 {
		text = string(unicode.ToUpper(r)) + text[n:]
	}
	fix := ""
	switch {
	case errors.Is(err, ErrNotInstalled):
		fix = "Install it from ollama.com. Flockdeck looks for it again at the next Test or session, with no restart."
	case errors.Is(err, ErrNoGPUFit):
		fix = "Lower the context length in Settings > Providers, or choose a smaller model."
	case errors.Is(err, ErrLowMemory):
		fix = "Close programs that use a lot of memory, then try again."
	case errors.Is(err, ErrNoDiskSpace):
		fix = "Free some space on that disk, then download it again."
	case errors.Is(err, ErrTooBig):
		fix = "Choose a smaller model for this provider in Settings > Providers."
	}
	if fix == "" {
		return text
	}
	return strings.TrimSuffix(text, ".") + ". " + fix
}

// Errors Prepare returns that the caller may act on.
var (
	ErrNotInstalled = errors.New("Ollama is not installed")
	// ErrModelMissing means the model must be downloaded with Pull first.
	ErrModelMissing = errors.New("the model is not downloaded")
	ErrNoGPUFit     = errors.New("This model doesn't fit in GPU memory at this context length")
	ErrLowMemory    = errors.New("not enough free memory to load a model")
	// ErrDownloading means the model is being downloaded, and a session can
	// start once that ends.
	ErrDownloading = errors.New("the model is being downloaded")
	// ErrNoDiskSpace is a download the disk has no room for.
	ErrNoDiskSpace = errors.New("there is not enough disk space for the model")
	// ErrTooBig is a model larger than the computer's GPU memory, found
	// before it is downloaded.
	ErrTooBig = errors.New("this model is too big for this machine")
	// ErrNotDownloading is a cancel with no download to end.
	ErrNotDownloading = errors.New("no download of the model is under way")
)
