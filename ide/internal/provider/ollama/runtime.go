// Package ollama runs an Ollama server for a local-model provider: it starts
// `ollama serve` on a port of Flockdeck's own with the settings Flockdeck
// chose and loads the model only when it fits in GPU memory. localserver
// counts the sessions using it and stops it once they have all ended and the
// idle timeout has passed.
//
// It never installs Ollama and only downloads a model when Pull is called,
// which the UI does on a click.
package ollama

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/diskfree"
	"github.com/jmwri/flockdeck/ide/internal/provider/localserver"
)

// Memory reports the system memory free now, in bytes.
type Memory interface {
	Free() (uint64, error)
}

// Timer is a pending call that can be cancelled.
type Timer = localserver.Timer

// Options configure a Runtime. Zero values take the defaults.
type Options struct {
	// Program finds the ollama program. Default Find.
	Program func() (string, error)
	// Memory reads free system memory. Default the operating system's.
	Memory Memory
	// MemoryFloor is the free system memory below which a model is not
	// loaded, in bytes. Default 6 GB.
	MemoryFloor uint64
	// TrayURL is the Ollama app's own server, checked for a loaded model.
	// Default http://127.0.0.1:11434.
	TrayURL string
	// AfterFunc schedules the idle stop. Default time.AfterFunc.
	AfterFunc func(time.Duration, func()) Timer
	// StartTimeout bounds the wait for the server to answer. Default 30 s.
	StartTimeout time.Duration
	// LoadTimeout bounds loading the model. Default 10 minutes, for the
	// first load of a big model from disk.
	LoadTimeout time.Duration
	// Changed, if set, is called with a provider's new status whenever it
	// changes. It must not call back into the Runtime.
	Changed func(id string, s Status)
	// Client makes the HTTP calls. Default a client with no timeout of its
	// own; every call has a context.
	Client *http.Client
	// DiskFree reads the space free on the disk that holds a folder.
	// Default the operating system's.
	DiskFree func(dir string) (uint64, error)
	// ModelsDir is where Ollama keeps models. Default OLLAMA_MODELS, else
	// .ollama/models in the home folder.
	ModelsDir string
}

const (
	defaultMemoryFloor = 6 << 30
	defaultTrayURL     = "http://127.0.0.1:11434"
	defaultLoadTimeout = 10 * time.Minute
	// trayTimeout bounds the check of the Ollama app's server, which is
	// usually not running at all.
	trayTimeout = 2 * time.Second
	// unloadTimeout bounds unloading a model that did not fit.
	unloadTimeout = 30 * time.Second
)

// Runtime runs one Ollama server per provider. It is safe for concurrent
// use.
type Runtime struct {
	opts Options
	ls   *localserver.Runtime[Spec]

	mu sync.Mutex
	// pulls has the download under way of each provider that has one.
	pulls map[string]*download
}

// download is a download under way: stop ends it, and cancelled says it
// was ended so, not failed.
type download struct {
	stop      context.CancelFunc
	cancelled bool
}

// New returns a Runtime with opts, defaults filled.
func New(opts Options) *Runtime {
	if opts.Program == nil {
		opts.Program = Find
	}
	if opts.Memory == nil {
		opts.Memory = SystemMemory{}
	}
	if opts.MemoryFloor == 0 {
		opts.MemoryFloor = defaultMemoryFloor
	}
	if opts.TrayURL == "" {
		opts.TrayURL = defaultTrayURL
	}
	if opts.LoadTimeout <= 0 {
		opts.LoadTimeout = defaultLoadTimeout
	}
	if opts.Client == nil {
		opts.Client = &http.Client{}
	}
	if opts.DiskFree == nil {
		opts.DiskFree = diskfree.Free
	}
	if opts.ModelsDir == "" {
		opts.ModelsDir = modelsDir()
	}
	r := &Runtime{opts: opts, pulls: map[string]*download{}}
	r.ls = localserver.New[Spec](kind{r}, localserver.Options{
		AfterFunc: opts.AfterFunc, StartTimeout: opts.StartTimeout, Changed: opts.Changed,
	})
	return r
}

// Prepare readies the provider's server for one more session and returns
// the base URL `claude` should use. Each successful Prepare must be matched
// by a Release.
func (r *Runtime) Prepare(ctx context.Context, spec Spec) (string, error) {
	url, err := r.ls.Prepare(ctx, spec)
	if errors.Is(err, localserver.ErrPinned) {
		return "", fmt.Errorf("%w: %s", ErrDownloading, spec.Model)
	}
	return url, err
}

// Release says one session on the provider has ended. After the last one,
// the server stops once the idle timeout has passed.
func (r *Runtime) Release(spec Spec) { r.ls.Release(spec) }

// Status returns the provider's status. A provider never prepared is
// Stopped.
func (r *Runtime) Status(id string) Status { return r.ls.Status(id) }

// Forget lets go of the server of the provider with id once no session uses
// it.
func (r *Runtime) Forget(id string) { r.ls.Forget(id) }

// Close stops every server now, whatever is using it. Prepare and Pull fail
// after Close.
func (r *Runtime) Close() { r.ls.Close() }

// Pull downloads the provider's model, starting the server if it is not
// running, and passes the download's progress to progress as it comes. The
// status is Downloading meanwhile, with the progress in whole percent steps.
func (r *Runtime) Pull(ctx context.Context, spec Spec, progress func(PullProgress)) error {
	spec = spec.withDefaults()
	err := r.ls.Pinned(ctx, spec, Status{State: Downloading}, func(ctx context.Context, w localserver.Work) error {
		return r.pull(ctx, spec, w, progress)
	})
	if errors.Is(err, localserver.ErrPinned) {
		return fmt.Errorf("%w: %s", ErrDownloading, spec.Model)
	}
	return err
}

// pull runs the download on the server w holds.
func (r *Runtime) pull(ctx context.Context, spec Spec, w localserver.Work, progress func(PullProgress)) error {
	pullCtx, stopPull := context.WithCancel(ctx)
	defer stopPull()
	mine := &download{stop: stopPull}
	r.mu.Lock()
	r.pulls[spec.ID] = mine
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.pulls, spec.ID)
		r.mu.Unlock()
	}()
	proc := w.Process
	// The first size Ollama gives, the model's largest part, is weighed
	// against the disk and the GPU before the rest comes down.
	var refused error
	weighed := false
	err := r.api(w.Base).pull(pullCtx, spec.Model, func(p PullProgress) {
		if !weighed && p.Total > 0 {
			weighed = true
			if refused = r.weigh(spec, proc, p); refused != nil {
				stopPull()
				return
			}
		}
		// A status per percent, not per line Ollama sends.
		if st := w.Status(); p.Total <= 0 || st.Total != p.Total || percent(st.Completed, p.Total) != percent(p.Completed, p.Total) {
			w.Set(Status{State: Downloading, Completed: p.Completed, Total: p.Total})
		}
		if progress != nil {
			progress(p)
		}
	})
	died := err != nil && pullCtx.Err() == nil && proc != nil && stoppedSoon(proc)
	r.mu.Lock()
	cancelled := mine.cancelled
	r.mu.Unlock()
	switch {
	case w.InUse():
		// Sessions use the server; it is as it was.
		w.Set(w.Before)
	case refused != nil:
		err = refused
		w.Set(Status{State: Refused, Code: cmp.Or(codeOf(refused), CodePullFailed), Reason: explain(refused)})
	case cancelled:
		err = nil
		w.Set(Status{State: Refused, Code: CodeModelMissing, Reason: fmt.Sprintf("The download of %s was cancelled. What came down is kept, so downloading it again goes on from there.", spec.Model)})
	case died:
		err = fmt.Errorf("%w during the download of %s", proc.ExitError(), spec.Model)
		w.Set(Status{State: Refused, Code: CodePullFailed, Reason: explain(err) + ". What came down is kept, so downloading it again goes on from there."})
	case err != nil && noSpace(err):
		w.Set(Status{State: Refused, Code: CodePullFailed, Reason: fmt.Sprintf("The disk that holds %s is full, so the download of %s stopped. Free some space, then download it again: what came down is kept.", r.opts.ModelsDir, spec.Model)})
	case err != nil:
		w.Set(Status{State: Refused, Code: CodePullFailed, Reason: fmt.Sprintf("The download of %s failed: %v. Check the model name at ollama.com/library and the connection, then download it again.", spec.Model, err)})
	default:
		// Running, but with no model loaded until a session asks.
		w.Set(Status{State: Stopped})
	}
	return err
}

func percent(done, total int64) int64 { return done * 100 / total }

// stoppedSoon says proc has ended, or ends within a moment: a download cut
// off is seen before the process that cut it is.
func stoppedSoon(proc *localserver.Process) bool {
	select {
	case <-proc.Exited():
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}

// diskSpare is the space left free after a download, for Ollama's own files.
const diskSpare = 1 << 30

// weigh says why the download p is the start of cannot be used: the disk
// has no room for it, or the machine's GPU memory is smaller than the model
// itself, which then would download and never load. Nil when it may go on,
// or when either is not known.
func (r *Runtime) weigh(spec Spec, proc *localserver.Process, p PullProgress) error {
	dir := r.opts.ModelsDir
	need := uint64(max(0, p.Total-p.Completed))
	if free, err := r.opts.DiskFree(existing(dir)); err == nil && free < need+diskSpare {
		return fmt.Errorf("%w: %s needs about %s more, and the disk that holds %s has %s free", ErrNoDiskSpace, spec.Model, gigabytes(need+diskSpare), dir, gigabytes(free))
	}
	gpus, ok := proc.Also().(*gpuLog)
	if !ok {
		return nil
	}
	gpu, found := gpus.memory()
	switch {
	case !found:
		return nil
	case gpu == 0:
		return fmt.Errorf("%w: Ollama found no GPU it can use on this machine, and a model runs here only wholly in GPU memory", ErrTooBig)
	case gpu < uint64(p.Total):
		return fmt.Errorf("%w: %s is about %s, more than this machine's %s of GPU memory, so it would download and then not load", ErrTooBig, spec.Model, gigabytes(uint64(p.Total)), gigabytes(gpu))
	}
	return nil
}

// CancelPull ends the download of the provider id's model under way. What
// came down is kept by Ollama, and a download again goes on from there.
func (r *Runtime) CancelPull(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.pulls[id]
	if p == nil {
		return ErrNotDownloading
	}
	p.cancelled = true
	p.stop()
	return nil
}

// noSpace says err is the disk filling up, as Ollama says it on each system.
func noSpace(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "no space left on device") || strings.Contains(text, "not enough space on the disk")
}

// modelsDir is where Ollama keeps its models.
func modelsDir() string {
	if dir := os.Getenv("OLLAMA_MODELS"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, ".ollama", "models")
}

// existing is dir, or the nearest folder above it there is, whose disk it is on.
func existing(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return dir
		}
		dir = up
	}
}

func (r *Runtime) api(base string) api { return api{base: base, client: r.opts.Client} }

// kind is Ollama as localserver runs it.
type kind struct{ rt *Runtime }

func (kind) Name() string { return "Ollama" }

// Find reads the runtime's option at each start, so a program installed
// since is found with no restart.
func (k kind) Find(Spec) (string, error) { return k.rt.opts.Program() }

func (kind) Command(_ string, spec Spec) localserver.Command {
	return localserver.Command{Args: []string{"serve"}, Env: spec.serverEnv(os.Environ()), Also: &gpuLog{}}
}

func (k kind) Probe(ctx context.Context, base string) error { return k.rt.api(base).version(ctx) }

// Ready checks the model is present, then loads it wholly in GPU memory.
func (k kind) Ready(ctx context.Context, base string, spec Spec, _ *localserver.Process, say func(Status)) (Status, error) {
	a := k.rt.api(base)
	present, err := a.has(ctx, spec.Model)
	if err != nil {
		return Status{}, err
	}
	if !present {
		return Status{}, fmt.Errorf("%w: %s", ErrModelMissing, spec.Model)
	}
	warning := k.rt.trayWarning(ctx)
	if err := k.rt.checkMemory(); err != nil {
		return Status{}, err
	}
	say(Status{State: Loading, Warning: warning})
	vram, err := k.rt.load(ctx, a, spec.Model)
	if err != nil {
		return Status{}, err
	}
	return Status{VRAM: vram, Warning: warning}, nil
}

func (kind) Busy(was, want Spec) error {
	if !sameModel(was.Model, want.Model) {
		// Ollama keeps one model loaded, so a second would push the first
		// out on every turn.
		return fmt.Errorf("Ollama is running %s for this provider's other sessions and loads one model at a time. Use %s, or end those sessions to use %s", was.Model, was.Model, want.Model)
	}
	return errors.New("Ollama is running with this provider's earlier settings; end its sessions to use the new ones")
}

func (kind) Explain(err error) (string, Code) { return explain(err), codeOf(err) }

// trayWarning says so when the Ollama app's server has a model loaded,
// because two loaded models use the GPU twice. The app not running is not
// worth a word.
func (r *Runtime) trayWarning(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, trayTimeout)
	defer cancel()
	tray := api{base: strings.TrimRight(r.opts.TrayURL, "/"), client: r.opts.Client}
	models, err := tray.running(ctx)
	if err != nil || len(models) == 0 {
		return ""
	}
	names := make([]string, len(models))
	for i, m := range models {
		names[i] = m.Name
	}
	return fmt.Sprintf("The Ollama app has %s loaded as well, so both models are using GPU memory. Quit the Ollama app or unload its model if this one runs slowly.", strings.Join(names, ", "))
}

func (r *Runtime) checkMemory() error {
	free, err := r.opts.Memory.Free()
	if err != nil {
		return fmt.Errorf("could not read free memory, so the model was not loaded: %w", err)
	}
	if floor := r.opts.MemoryFloor; free < floor {
		return fmt.Errorf("%w: %s free, at least %s needed", ErrLowMemory, gigabytes(free), gigabytes(floor))
	}
	return nil
}

// load loads model and returns the GPU memory it uses. A model that does not
// fit wholly in GPU memory is unloaded again and refused.
func (r *Runtime) load(ctx context.Context, a api, model string) (uint64, error) {
	loadCtx, cancel := context.WithTimeout(ctx, r.opts.LoadTimeout)
	defer cancel()
	if err := a.load(loadCtx, model); err != nil {
		if isNotFound(err) {
			return 0, fmt.Errorf("%w: %s", ErrModelMissing, model)
		}
		return 0, fmt.Errorf("Ollama could not load %s: %w", model, err)
	}
	models, err := a.running(loadCtx)
	if err != nil {
		return 0, err
	}
	for _, m := range models {
		if !sameModel(m.Name, model) && !sameModel(m.Model, model) {
			continue
		}
		if m.SizeVRAM < m.Size {
			unloadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unloadTimeout)
			defer cancel()
			if err := a.unload(unloadCtx, model); err != nil {
				return 0, fmt.Errorf("%w (%s of %s in GPU memory), and unloading it failed: %v", ErrNoGPUFit, gigabytes(m.SizeVRAM), gigabytes(m.Size), err)
			}
			return 0, fmt.Errorf("%w (%s of %s in GPU memory)", ErrNoGPUFit, gigabytes(m.SizeVRAM), gigabytes(m.Size))
		}
		return m.SizeVRAM, nil
	}
	return 0, fmt.Errorf("Ollama did not report %s as loaded", model)
}

func gigabytes(b uint64) string {
	return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
}
