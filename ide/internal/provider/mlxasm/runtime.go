// Package mlxasm runs mlx-asm for a local-model provider: the program the
// user built from github.com/lintware/mlx-asm, serving a GGUF model file the
// user gives, on a loopback port of Flockdeck's own. localserver starts it on
// the first session, counts the sessions using it, starts it again when it
// stops under them and stops it once they have ended and the idle timeout
// has passed.
//
// mlx-asm has no licence, so Flockdeck never bundles, downloads or installs
// it, and it downloads no model for it either.
package mlxasm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/provider/localserver"
)

// Options configure a Runtime. Zero values take the defaults.
type Options struct {
	// LookPath finds a program on PATH. Default exec.LookPath.
	LookPath func(name string) (string, error)
	// GOOS is the machine's system. Default runtime.GOOS.
	GOOS string
	// AfterFunc schedules the idle stop. Default time.AfterFunc.
	AfterFunc func(time.Duration, func()) localserver.Timer
	// StartTimeout bounds the wait for the server to answer, which it does
	// only once the model is loaded. Default 10 minutes, for the first load
	// of a big model from disk.
	StartTimeout time.Duration
	// Changed, if set, is called with a provider's new status whenever it
	// changes. It must not call back into the Runtime.
	Changed func(id string, s localserver.Status)
	// Client makes the HTTP calls. Default a client with no timeout of its
	// own; every call has a context.
	Client *http.Client
}

const defaultStartTimeout = 10 * time.Minute

// program is the name mlx-asm's build gives its program.
const program = "mlx-asm"

// Runtime runs one mlx-asm server per provider.
type Runtime = localserver.Runtime[Spec]

// New returns a Runtime with opts, defaults filled.
func New(opts Options) *Runtime {
	if opts.LookPath == nil {
		opts.LookPath = exec.LookPath
	}
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	if opts.StartTimeout <= 0 {
		opts.StartTimeout = defaultStartTimeout
	}
	if opts.Client == nil {
		opts.Client = &http.Client{}
	}
	return localserver.New[Spec](kind{opts}, localserver.Options{
		AfterFunc: opts.AfterFunc, StartTimeout: opts.StartTimeout, Changed: opts.Changed,
	})
}

// kind is mlx-asm as localserver runs it.
type kind struct{ opts Options }

func (kind) Name() string { return program }

// Find finds mlx-asm, at the path given or on PATH, and checks the model
// files are there: mlx-asm loads the model before it answers at all.
func (k kind) Find(spec Spec) (string, error) {
	if r := provider.MLXASMUnavailable(k.opts.GOOS); r != nil {
		return "", &refusal{Refusal: *r}
	}
	path := spec.Program
	if path == "" {
		found, err := k.opts.LookPath(program)
		if err != nil {
			return "", errNotInstalled
		}
		path = found
	} else if !regular(path) {
		return "", &refusal{
			Refusal: provider.Refusal{Why: "There is no mlx-asm program at " + localserver.Redact(path), Fix: "Check its path in Settings > Providers"},
			code:    CodeNotInstalled,
		}
	}
	for _, f := range []struct{ what, path string }{{"model", spec.ModelPath}, {"draft model", spec.DraftPath}} {
		if f.path != "" && !regular(f.path) {
			return "", &refusal{
				Refusal: provider.Refusal{Why: "There is no " + f.what + " file at " + localserver.Redact(f.path), Fix: "Check the " + f.what + "'s path in Settings > Providers"},
				code:    CodeModelMissing,
			}
		}
	}
	return path, nil
}

// regular says path is a file, and not a folder.
func regular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (k kind) Command(_ string, spec Spec) localserver.Command {
	return localserver.Command{Args: spec.args(k.opts.GOOS), Env: spec.env(os.Environ(), k.opts.GOOS)}
}

// Probe asks for the model list, which mlx-asm answers once it has loaded
// the model and is listening.
func (k kind) Probe(ctx context.Context, base string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/models", nil)
	if err != nil {
		return err
	}
	resp, err := k.opts.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("mlx-asm answered %s", resp.Status)
	}
	return nil
}

// Ready needs nothing more: mlx-asm answers only once its model is loaded.
func (kind) Ready(context.Context, string, Spec, *localserver.Process, func(localserver.Status)) (localserver.Status, error) {
	return localserver.Status{}, nil
}

func (kind) Busy(Spec, Spec) error {
	return errors.New("mlx-asm is running with this provider's earlier settings; end its sessions to use the new ones")
}

func (kind) Explain(err error) (string, localserver.Code) {
	var r *refusal
	if errors.As(err, &r) {
		return r.text(), r.code
	}
	return localserver.Redact(err.Error()), ""
}

// The codes of the refusals the UI offers a next step for.
const (
	CodeNotInstalled localserver.Code = "not_installed"
	CodeModelMissing localserver.Code = "model_missing"
)

// refusal is a start refused in a way the user can fix, with the code of
// the refusal for the UI.
type refusal struct {
	provider.Refusal
	code localserver.Code
}

// text is the refusal as a status says it.
func (r *refusal) text() string { return r.Refusal.Error() + "." }

var errNotInstalled = &refusal{
	Refusal: provider.Refusal{Why: "mlx-asm is not installed on this machine", Fix: "Build it from github.com/lintware/mlx-asm and give its path in Settings > Providers"},
	code:    CodeNotInstalled,
}
