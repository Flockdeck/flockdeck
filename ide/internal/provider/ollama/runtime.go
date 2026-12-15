// Package ollama runs an Ollama server for a local-model provider: it starts
// `ollama serve` on a port of Flockdeck's own with the settings Flockdeck
// chose, loads the model only when it fits in GPU memory, counts the sessions
// using it, and stops it once they have all ended and the idle timeout has
// passed.
//
// It never installs Ollama and only downloads a model when Pull is called,
// which the UI does on a click.
package ollama

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/diskfree"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Memory reports the system memory free now, in bytes.
type Memory interface {
	Free() (uint64, error)
}

// Timer is a pending call that can be cancelled.
type Timer interface {
	Stop() bool
}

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
	defaultMemoryFloor  = 6 << 30
	defaultTrayURL      = "http://127.0.0.1:11434"
	defaultStartTimeout = 30 * time.Second
	defaultLoadTimeout  = 10 * time.Minute
	// pollInterval is how often a starting server is asked for its version.
	pollInterval = 100 * time.Millisecond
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

	// ctx ends when Close is called, and with it every start, load and
	// download under way.
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	servers map[string]*server
	closed  bool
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
	if opts.AfterFunc == nil {
		opts.AfterFunc = func(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }
	}
	if opts.StartTimeout <= 0 {
		opts.StartTimeout = defaultStartTimeout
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
	ctx, cancel := context.WithCancel(context.Background())
	return &Runtime{opts: opts, ctx: ctx, cancel: cancel, servers: map[string]*server{}}
}

// bound is ctx, ended also by Close.
func (r *Runtime) bound(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

// server is one provider's Ollama server.
type server struct {
	rt *Runtime
	id string

	// prep is held while the server is started, loaded or stopped, so
	// those never overlap; lock takes it. A download holds it only to start
	// the server. Release does not take it.
	prep chan struct{}

	mu     sync.Mutex
	spec   Spec
	proc   *serveProcess
	loaded bool // the model was loaded and fit
	refs   int
	idle   Timer
	// idleGen tells a stale idle stop from the current one: it changes
	// whenever a pending stop is cancelled.
	idleGen int
	status  Status
	// pulling says a download is under way: nothing may stop or restart
	// the server meanwhile.
	pulling bool
	// stopPull ends the download under way, and cancelled says it was
	// ended so, not failed.
	stopPull  context.CancelFunc
	cancelled bool
	// restarted is when the server was last started again after it
	// stopped under its sessions, so that one that keeps stopping is not
	// started over and over.
	restarted time.Time
}

// restartEvery is how often a server that stops under its sessions is
// started again for them: once a minute at most.
const restartEvery = time.Minute

// lock takes prep, or gives up when ctx ends first.
func (s *server) lock(ctx context.Context) error {
	select {
	case s.prep <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *server) unlock() { <-s.prep }

// Prepare readies the provider's server for one more session and returns
// the base URL `claude` should use. Each successful Prepare must be matched
// by a Release.
func (r *Runtime) Prepare(ctx context.Context, spec Spec) (string, error) {
	ctx, cancel := r.bound(ctx)
	defer cancel()
	s, err := r.server(spec)
	if err != nil {
		return "", err
	}
	if err := s.lock(ctx); err != nil {
		return "", err
	}
	defer s.unlock()
	s.mu.Lock()
	pulling := s.pulling
	s.mu.Unlock()
	if pulling {
		return "", fmt.Errorf("%w: %s", ErrDownloading, spec.Model)
	}
	s.cancelIdle()
	if err := s.bringUp(ctx, spec.withDefaults()); err != nil {
		s.fail(err)
		return "", err
	}
	s.mu.Lock()
	s.refs++
	url := s.spec.baseURL()
	s.mu.Unlock()
	return url, nil
}

// Release says one session on the provider has ended. After the last one,
// the server stops once the idle timeout has passed.
func (r *Runtime) Release(spec Spec) {
	r.mu.Lock()
	s := r.servers[spec.ID]
	r.mu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs == 0 {
		return
	}
	s.refs--
	if s.refs == 0 {
		s.scheduleIdleLocked()
	}
}

// Pull downloads the provider's model, starting the server if it is not
// running, and passes the download's progress to progress as it comes. The
// status is Downloading meanwhile, with the progress in whole percent steps.
func (r *Runtime) Pull(ctx context.Context, spec Spec, progress func(PullProgress)) error {
	ctx, cancel := r.bound(ctx)
	defer cancel()
	s, err := r.server(spec)
	if err != nil {
		return err
	}
	if err := s.lock(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	pulling := s.pulling
	s.mu.Unlock()
	if pulling {
		s.unlock()
		return fmt.Errorf("%w: %s", ErrDownloading, spec.Model)
	}
	s.cancelIdle()
	spec = spec.withDefaults()
	if err := s.start(ctx, spec); err != nil {
		s.fail(err)
		s.unlock()
		return err
	}
	s.mu.Lock()
	before := s.status
	s.pulling = true
	s.setLocked(Status{State: Downloading})
	s.mu.Unlock()
	// Starts wait for nothing while the model downloads: they are refused
	// at once, and nothing stops the server until the download ends.
	s.unlock()
	defer func() {
		s.mu.Lock()
		s.pulling = false
		s.mu.Unlock()
		s.idleIfUnused()
	}()
	pullCtx, stopPull := context.WithCancel(ctx)
	defer stopPull()
	s.mu.Lock()
	s.stopPull, s.cancelled = stopPull, false
	proc := s.proc
	s.mu.Unlock()
	// The first size Ollama gives, the model's largest part, is weighed
	// against the disk and the GPU before the rest comes down.
	var refused error
	weighed := false
	err = s.api().pull(pullCtx, spec.Model, func(p PullProgress) {
		if !weighed && p.Total > 0 {
			weighed = true
			if refused = s.weigh(spec, p); refused != nil {
				stopPull()
				return
			}
		}
		s.mu.Lock()
		// A status per percent, not per line Ollama sends.
		if p.Total > 0 && s.status.Total == p.Total && percent(s.status.Completed, p.Total) == percent(p.Completed, p.Total) {
			s.mu.Unlock()
		} else {
			s.setLocked(Status{State: Downloading, Completed: p.Completed, Total: p.Total})
			s.mu.Unlock()
		}
		if progress != nil {
			progress(p)
		}
	})
	died := err != nil && pullCtx.Err() == nil && proc != nil && stoppedSoon(proc)
	s.mu.Lock()
	cancelled := s.cancelled
	s.stopPull, s.cancelled = nil, false
	switch {
	case s.loaded:
		// Sessions use the server; it is as it was.
		s.setLocked(before)
	case refused != nil:
		err = refused
		s.setLocked(Status{State: Refused, Code: cmp.Or(codeOf(refused), CodePullFailed), Reason: explain(refused)})
	case cancelled:
		err = nil
		s.setLocked(Status{State: Refused, Code: CodeModelMissing, Reason: fmt.Sprintf("The download of %s was cancelled. What came down is kept, so downloading it again goes on from there.", spec.Model)})
	case died:
		err = fmt.Errorf("%w during the download of %s", proc.exitError(), spec.Model)
		s.setLocked(Status{State: Refused, Code: CodePullFailed, Reason: explain(err) + ". What came down is kept, so downloading it again goes on from there."})
	case err != nil && noSpace(err):
		s.setLocked(Status{State: Refused, Code: CodePullFailed, Reason: fmt.Sprintf("The disk that holds %s is full, so the download of %s stopped. Free some space, then download it again: what came down is kept.", s.rt.opts.ModelsDir, spec.Model)})
	case err != nil:
		s.setLocked(Status{State: Refused, Code: CodePullFailed, Reason: fmt.Sprintf("The download of %s failed: %v. Check the model name at ollama.com/library and the connection, then download it again.", spec.Model, err)})
	default:
		// Running, but with no model loaded until a session asks.
		s.setLocked(Status{State: Stopped})
	}
	s.mu.Unlock()
	return err
}

func percent(done, total int64) int64 { return done * 100 / total }

// stoppedSoon says proc has ended, or ends within a moment: a download cut
// off is seen before the process that cut it is.
func stoppedSoon(proc *serveProcess) bool {
	select {
	case <-proc.exited:
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}

// diskSpare is the space left free after a download, for Ollama's own files.
const diskSpare = 1 << 30

// weigh says why the download p is the start of cannot be used: the disk
// has no room for it, or the computer's GPU memory is smaller than the model
// itself, which then would download and never load. Nil when it may go on,
// or when either is not known.
func (s *server) weigh(spec Spec, p PullProgress) error {
	dir := s.rt.opts.ModelsDir
	need := uint64(max(0, p.Total-p.Completed))
	if free, err := s.rt.opts.DiskFree(existing(dir)); err == nil && free < need+diskSpare {
		return fmt.Errorf("%w: %s needs about %s more, and the disk that holds %s has %s free", ErrNoDiskSpace, spec.Model, gigabytes(need+diskSpare), dir, gigabytes(free))
	}
	s.mu.Lock()
	proc := s.proc
	s.mu.Unlock()
	if proc == nil {
		return nil
	}
	gpu, found := proc.gpus.memory()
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
	s := r.servers[id]
	r.mu.Unlock()
	if s == nil {
		return ErrNotDownloading
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopPull == nil {
		return ErrNotDownloading
	}
	s.cancelled = true
	s.stopPull()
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

// Status returns the provider's status. A provider never prepared is
// Stopped.
func (r *Runtime) Status(id string) Status {
	r.mu.Lock()
	s := r.servers[id]
	r.mu.Unlock()
	if s == nil {
		return Status{State: Stopped}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// Close stops every server now, whatever is using it. Prepare and Pull fail
// after Close.
func (r *Runtime) Close() {
	r.mu.Lock()
	r.closed = true
	servers := make([]*server, 0, len(r.servers))
	for _, s := range r.servers {
		servers = append(servers, s)
	}
	r.mu.Unlock()
	// Whatever is starting, loading or downloading gives up first, so
	// nothing here waits for it.
	r.cancel()
	for _, s := range servers {
		_ = s.lock(context.Background())
		s.cancelIdle()
		s.stop()
		s.unlock()
	}
}

// server returns the provider's server, made on first use. Two providers
// cannot share a port.
func (r *Runtime) server(spec Spec) (*server, error) {
	if err := spec.validate(); err != nil {
		return nil, err
	}
	port := spec.withDefaults().Port
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("Flockdeck is shutting down")
	}
	for id, other := range r.servers {
		if id == spec.ID {
			continue
		}
		other.mu.Lock()
		taken := other.proc != nil && other.spec.Port == port
		other.mu.Unlock()
		if taken {
			return nil, fmt.Errorf("port %d is in use by the Ollama provider %s. Give each provider its own port in Settings > Providers", port, id)
		}
	}
	s := r.servers[spec.ID]
	if s == nil {
		s = &server{rt: r, id: spec.ID, spec: spec.withDefaults(), status: Status{State: Stopped}, prep: make(chan struct{}, 1)}
		r.servers[spec.ID] = s
	}
	return s, nil
}

// bringUp makes the server ready for spec: started, model present and
// loaded wholly in GPU memory. The caller holds prep.
func (s *server) bringUp(ctx context.Context, spec Spec) error {
	s.mu.Lock()
	ready := s.loaded && s.proc != nil && s.proc.running() && s.spec.sameServer(spec)
	s.mu.Unlock()
	if ready {
		return nil
	}
	if err := s.start(ctx, spec); err != nil {
		return err
	}
	a := s.api()
	present, err := a.has(ctx, spec.Model)
	if err != nil {
		return err
	}
	if !present {
		return fmt.Errorf("%w: %s", ErrModelMissing, spec.Model)
	}
	warning := s.trayWarning(ctx)
	if err := s.checkMemory(); err != nil {
		return err
	}
	s.set(Status{State: Loading, Warning: warning})
	vram, err := s.load(ctx, a, spec.Model)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.loaded = true
	s.setLocked(Status{State: Ready, VRAM: vram, Warning: warning})
	s.mu.Unlock()
	return nil
}

// start makes sure a server with spec's settings is running and answering.
// A running server with other settings and no sessions is restarted.
func (s *server) start(ctx context.Context, spec Spec) error {
	s.mu.Lock()
	running := s.proc != nil && s.proc.running()
	same := s.spec.sameServer(spec)
	busy := s.refs > 0
	was := s.spec
	s.mu.Unlock()
	if running && same {
		return nil
	}
	if running && busy && !sameModel(was.Model, spec.Model) {
		// Ollama keeps one model loaded, so a second would push the first
		// out on every turn.
		return fmt.Errorf("Ollama is running %s for this provider's other sessions and loads one model at a time. Use %s, or end those sessions to use %s", was.Model, was.Model, spec.Model)
	}
	if running && busy {
		return errors.New("Ollama is running with this provider's earlier settings; end its sessions to use the new ones")
	}
	s.stop()
	program, err := s.rt.opts.Program()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.spec = spec
	s.setLocked(Status{State: Starting})
	s.mu.Unlock()
	a := s.api()
	if taken(ctx, a, spec) {
		return fmt.Errorf("port %d is already in use by another program. Choose another port for this provider in Settings > Providers", spec.Port)
	}
	proc, err := startServe(program, spec.serverEnv(os.Environ()))
	if err != nil {
		return fmt.Errorf("could not start Ollama: %w", err)
	}
	s.mu.Lock()
	s.proc = proc
	s.mu.Unlock()
	go s.watch(proc)
	return s.waitAnswering(ctx, a, proc)
}

// watch notices the server ending when Flockdeck did not stop it.
func (s *server) watch(proc *serveProcess) {
	defer guard.Recover("watching the model runtime")
	<-proc.exited
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.proc != proc {
		return
	}
	s.proc = nil
	s.loaded = false
	// Sessions on it would fail each turn from now: it is started again for
	// them, unless it stopped as soon as it was started again.
	again := s.refs > 0 && time.Since(s.restarted) >= restartEvery && s.rt.ctx.Err() == nil
	why := "Ollama stopped by itself"
	if last := lastLine(proc.output.String()); last != "" {
		why += " (it said: " + last + ")"
	}
	switch {
	case again:
		s.restarted = time.Now()
		s.setLocked(Status{State: Starting, Reason: why + ". Starting it again for the sessions using it."})
		go s.restart()
	case s.refs > 0:
		s.setLocked(Status{State: Refused, Reason: why + ", again within a minute of starting. Its sessions cannot go on until it runs: check Ollama, then restart them."})
	default:
		s.setLocked(Status{State: Stopped, Reason: why + ". It starts again with the next session."})
	}
}

// restart starts the server again for the sessions still using it, after
// it stopped by itself.
func (s *server) restart() {
	defer guard.Recover("starting the model runtime again")
	ctx, cancel := s.rt.bound(context.Background())
	defer cancel()
	if s.lock(ctx) != nil {
		return
	}
	defer s.unlock()
	s.mu.Lock()
	spec, users, running := s.spec, s.refs, s.proc != nil
	s.mu.Unlock()
	if users == 0 || running {
		return
	}
	if err := s.bringUp(ctx, spec); err != nil {
		// fail leaves a server in use alone; this one is no use to them.
		s.set(Status{State: Refused, Reason: "Ollama stopped by itself and could not be started again. " + explain(err), Code: codeOf(err)})
	}
}

// taken says something not ours holds spec's port, so our server would
// fail to listen there: another Ollama answering, or a program that is not
// Ollama at all.
func taken(ctx context.Context, a api, spec Spec) bool {
	if probe(ctx, a) == nil {
		return true
	}
	l, err := net.Listen("tcp", spec.hostPort())
	if err != nil {
		return true
	}
	_ = l.Close()
	return false
}

// probe asks the server for its version once, briefly.
func probe(ctx context.Context, a api) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return a.version(ctx)
}

// waitAnswering polls /api/version until the server answers, it exits, or
// the start timeout passes.
func (s *server) waitAnswering(ctx context.Context, a api, proc *serveProcess) error {
	ctx, cancel := context.WithTimeout(ctx, s.rt.opts.StartTimeout)
	defer cancel()
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		if probe(ctx, a) == nil {
			return nil
		}
		select {
		case <-proc.exited:
			return proc.exitError()
		case <-ctx.Done():
			return fmt.Errorf("Ollama did not answer within %s", s.rt.opts.StartTimeout)
		case <-tick.C:
		}
	}
}

// trayWarning says so when the Ollama app's server has a model loaded,
// because two loaded models use the GPU twice. The app not running is not
// worth a word.
func (s *server) trayWarning(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, trayTimeout)
	defer cancel()
	tray := api{base: strings.TrimRight(s.rt.opts.TrayURL, "/"), client: s.rt.opts.Client}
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

func (s *server) checkMemory() error {
	free, err := s.rt.opts.Memory.Free()
	if err != nil {
		return fmt.Errorf("could not read free memory, so the model was not loaded: %w", err)
	}
	if floor := s.rt.opts.MemoryFloor; free < floor {
		return fmt.Errorf("%w: %s free, at least %s needed", ErrLowMemory, gigabytes(free), gigabytes(floor))
	}
	return nil
}

// load loads model and returns the GPU memory it uses. A model that does not
// fit wholly in GPU memory is unloaded again and refused.
func (s *server) load(ctx context.Context, a api, model string) (uint64, error) {
	loadCtx, cancel := context.WithTimeout(ctx, s.rt.opts.LoadTimeout)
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

// fail records err as the reason the provider was refused and stops the
// server, unless sessions are still using it: then their server stays as it
// is and only the caller hears of err. The caller holds prep.
func (s *server) fail(err error) {
	s.mu.Lock()
	inUse := s.refs > 0
	s.mu.Unlock()
	if inUse {
		return
	}
	s.stop()
	s.set(Status{State: Refused, Reason: explain(err), Code: codeOf(err)})
}

// stop ends the server now. The caller holds prep.
func (s *server) stop() {
	s.mu.Lock()
	proc := s.proc
	s.proc = nil
	s.loaded = false
	s.mu.Unlock()
	if proc == nil {
		return
	}
	proc.stop()
	s.set(Status{State: Stopped})
}

// cancelIdle cancels a pending idle stop.
func (s *server) cancelIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	s.idleGen++
}

// idleIfUnused schedules the idle stop when no session uses the server.
func (s *server) idleIfUnused() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs == 0 {
		s.scheduleIdleLocked()
	}
}

func (s *server) scheduleIdleLocked() {
	if s.proc == nil {
		return
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	s.idleGen++
	gen := s.idleGen
	s.idle = s.rt.opts.AfterFunc(s.spec.IdleTimeout, func() { s.idleStop(gen) })
}

// idleStop stops the server if nothing has used it since the stop was
// scheduled.
func (s *server) idleStop(gen int) {
	_ = s.lock(context.Background())
	defer s.unlock()
	s.mu.Lock()
	current := gen == s.idleGen && s.refs == 0 && !s.pulling
	if current {
		s.idle = nil
	}
	s.mu.Unlock()
	if current {
		s.stop()
	}
}

func (s *server) api() api {
	s.mu.Lock()
	defer s.mu.Unlock()
	return api{base: s.spec.baseURL(), client: s.rt.opts.Client}
}

func (s *server) set(st Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setLocked(st)
}

func (s *server) setLocked(st Status) {
	if st == s.status {
		return
	}
	s.status = st
	if f := s.rt.opts.Changed; f != nil {
		f(s.id, st)
	}
}

func gigabytes(b uint64) string {
	return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
}
