// Package localserver runs the local model servers of providers: it starts a
// server program on a loopback port of Flockdeck's own when a session first
// needs it, waits until it answers, counts the sessions using it, starts it
// again when it stops under them, and stops it once they have all ended and
// the idle timeout has passed.
//
// What differs between servers, such as Ollama and mlx-asm, is a Kind: how
// the program is found and started, how it is asked whether it answers, what
// readies it for a session, and how its errors read.
package localserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/guard"
)

// Spec is the part of a provider a Runtime reads. Each kind has its own, S.
type Spec[S any] interface {
	// Key names the provider. Sessions on one key share one server.
	Key() string
	// Filled is the spec with its zero settings given their defaults.
	Filled() S
	// Check says why the spec cannot be run, or nil.
	Check() error
	// ListenPort is the loopback port the server listens on.
	ListenPort() int
	// Idle is how long the server outlives its last session.
	Idle() time.Duration
	// SameServer says a server started for this spec can serve o as it is.
	SameServer(o S) bool
}

// Kind is what differs between kinds of server.
type Kind[S Spec[S]] interface {
	// Name is the server as messages name it, such as "Ollama".
	Name() string
	// Find finds the server's program for spec and checks that what it
	// needs to start is there, or says why it cannot start.
	Find(spec S) (string, error)
	// Command is how to start program for spec.
	Command(program string, spec S) Command
	// Probe asks the server at base, once and briefly, whether it answers.
	Probe(ctx context.Context, base string) error
	// Ready readies a started server for spec, showing a status meanwhile
	// with say, and returns the status it has once ready. The process is
	// the server's.
	Ready(ctx context.Context, base string, spec S, proc *Process, say func(Status)) (Status, error)
	// Busy is why a running server, whose sessions are using it as it was
	// started for running, cannot be changed for want.
	Busy(running, want S) error
	// Explain is err as a status says it, and the code of the refusal.
	Explain(err error) (string, Code)
}

// Timer is a pending call that can be cancelled.
type Timer interface {
	Stop() bool
}

// Options configure a Runtime. Zero values take the defaults.
type Options struct {
	// AfterFunc schedules the idle stop. Default time.AfterFunc.
	AfterFunc func(time.Duration, func()) Timer
	// StartTimeout bounds the wait for a started server to answer.
	// Default 30 s.
	StartTimeout time.Duration
	// Changed, if set, is called with a provider's new status whenever it
	// changes. It must not call back into the Runtime.
	Changed func(id string, s Status)
}

const (
	defaultStartTimeout = 30 * time.Second
	// pollInterval is how often a starting server is asked whether it
	// answers.
	pollInterval = 100 * time.Millisecond
	// probeTimeout bounds one question to a server.
	probeTimeout = time.Second
	// restartEvery is how often a server that stops under its sessions is
	// started again for them: once a minute at most.
	restartEvery = time.Minute
)

// ErrPinned is a Prepare refused while Pinned work, such as a download,
// holds the server.
var ErrPinned = errors.New("the server is held by work under way")

// ErrShuttingDown is any call after Close.
var ErrShuttingDown = errors.New("Flockdeck is shutting down")

// ErrGone is a Prepare or Pinned for a provider removed while it waited.
var ErrGone = errors.New("the provider was removed")

// Runtime runs one server per provider of one kind. It is safe for
// concurrent use.
type Runtime[S Spec[S]] struct {
	kind Kind[S]
	opts Options

	// ctx ends when Close is called, and with it every start and every
	// piece of Pinned work under way.
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	servers map[string]*server[S]
	closed  bool
}

// New returns a Runtime for kind with opts, defaults filled.
func New[S Spec[S]](kind Kind[S], opts Options) *Runtime[S] {
	if opts.AfterFunc == nil {
		opts.AfterFunc = func(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }
	}
	if opts.StartTimeout <= 0 {
		opts.StartTimeout = defaultStartTimeout
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Runtime[S]{kind: kind, opts: opts, ctx: ctx, cancel: cancel, servers: map[string]*server[S]{}}
}

// BaseURL is the address of a server on port, as claude is given it.
func BaseURL(port int) string { return "http://" + HostPort(port) }

// HostPort is the loopback address of a server on port, as it listens.
func HostPort(port int) string { return "127.0.0.1:" + strconv.Itoa(port) }

// Bound is ctx, ended also by Close.
func (r *Runtime[S]) Bound(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

// server is one provider's server.
type server[S Spec[S]] struct {
	rt *Runtime[S]
	id string

	// prep is held while the server is started, readied or stopped, so
	// those never overlap; lock takes it. Pinned work holds it only to
	// start the server. Release does not take it.
	prep chan struct{}

	mu    sync.Mutex
	spec  S
	proc  *Process
	ready bool // Kind.Ready succeeded for the server running
	refs  int
	idle  Timer
	// idleGen tells a stale idle stop from the current one: it changes
	// whenever a pending stop is cancelled.
	idleGen int
	status  Status
	// pinned says Pinned work is under way: nothing may stop or restart
	// the server meanwhile.
	pinned bool
	// restarted is when the server was last started again after it
	// stopped under its sessions, so that one that keeps stopping is not
	// started over and over.
	restarted time.Time
	// gone says the provider was removed: the server stops, and is dropped
	// from the runtime, as soon as nothing uses it. dropped says it was.
	gone, dropped bool
}

// lock takes prep, or gives up when ctx ends first.
func (s *server[S]) lock(ctx context.Context) error {
	select {
	case s.prep <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *server[S]) unlock() { <-s.prep }

// Prepare readies the provider's server for one more session and returns
// the base URL claude should use. Each successful Prepare must be matched
// by a Release.
func (r *Runtime[S]) Prepare(ctx context.Context, spec S) (string, error) {
	ctx, cancel := r.Bound(ctx)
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
	pinned, dropped := s.pinned, s.dropped
	s.mu.Unlock()
	if dropped {
		return "", ErrGone
	}
	if pinned {
		return "", ErrPinned
	}
	s.cancelIdle()
	if err := s.bringUp(ctx, spec.Filled()); err != nil {
		s.fail(err)
		return "", err
	}
	s.mu.Lock()
	s.refs++
	url := BaseURL(s.spec.ListenPort())
	s.mu.Unlock()
	return url, nil
}

// Release says one session on the provider has ended. After the last one,
// the server stops once the idle timeout has passed.
func (r *Runtime[S]) Release(spec S) {
	r.mu.Lock()
	s := r.servers[spec.Key()]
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

// Work is what Pinned work may do with the server it holds.
type Work struct {
	// Process is the server running.
	Process *Process
	// Base is its address.
	Base string
	// Status is the provider's status now, and Set changes it.
	Status func() Status
	Set    func(Status)
	// InUse says sessions use the server as readied for them, so the work
	// leaves the status as they had it.
	InUse func() bool
	// Before is the status the provider had as the work began.
	Before Status
}

// Pinned starts the provider's server if it is not running, without
// readying it, shows during as its status, and runs work with it held up:
// meanwhile nothing stops or restarts it, and Prepare is refused with
// ErrPinned. A second Pinned while one runs is refused with ErrPinned too.
// ctx is ended also by Close.
func (r *Runtime[S]) Pinned(ctx context.Context, spec S, during Status, work func(ctx context.Context, w Work) error) error {
	ctx, cancel := r.Bound(ctx)
	defer cancel()
	s, err := r.server(spec)
	if err != nil {
		return err
	}
	if err := s.lock(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	pinned, dropped := s.pinned, s.dropped
	s.mu.Unlock()
	if dropped {
		s.unlock()
		return ErrGone
	}
	if pinned {
		s.unlock()
		return ErrPinned
	}
	s.cancelIdle()
	spec = spec.Filled()
	if err := s.start(ctx, spec); err != nil {
		s.fail(err)
		s.unlock()
		return err
	}
	s.mu.Lock()
	before := s.status
	s.pinned = true
	s.setLocked(during)
	proc := s.proc
	s.mu.Unlock()
	// Starts wait for nothing while the work runs: they are refused at
	// once, and nothing stops the server until it ends.
	s.unlock()
	defer func() {
		s.mu.Lock()
		s.pinned = false
		s.mu.Unlock()
		s.idleIfUnused()
	}()
	return work(ctx, Work{
		Process: proc,
		Base:    BaseURL(spec.ListenPort()),
		Status: func() Status {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.status
		},
		Set: s.set,
		InUse: func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.ready
		},
		Before: before,
	})
}

// Hold takes the provider's start lock until release is called, as a start
// does, so a test can see what waits for it.
func (r *Runtime[S]) Hold(ctx context.Context, spec S) (release func(), err error) {
	s, err := r.server(spec)
	if err != nil {
		return nil, err
	}
	if err := s.lock(ctx); err != nil {
		return nil, err
	}
	return s.unlock, nil
}

// Running is the provider's server process, or nil when none runs.
func (r *Runtime[S]) Running(id string) *Process {
	r.mu.Lock()
	s := r.servers[id]
	r.mu.Unlock()
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc
}

// Status returns the provider's status. A provider never prepared is
// Stopped.
func (r *Runtime[S]) Status(id string) Status {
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

// Forget says the provider with id was removed. Its server stops, and the
// runtime lets go of it, once its last session ends and any Pinned work is
// done; at once when nothing uses it. A runtime that kept each removed
// provider grew with every one added and removed.
func (r *Runtime[S]) Forget(id string) {
	r.mu.Lock()
	s := r.servers[id]
	r.mu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gone = true
	if s.refs == 0 && !s.pinned {
		s.scheduleIdleLocked()
	}
}

// drop lets go of s, which was stopped for good.
func (r *Runtime[S]) drop(s *server[S]) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.servers[s.id] == s {
		delete(r.servers, s.id)
	}
}

// Close stops every server now, whatever is using it. Prepare and Pinned
// fail after Close.
func (r *Runtime[S]) Close() {
	r.mu.Lock()
	r.closed = true
	servers := make([]*server[S], 0, len(r.servers))
	for _, s := range r.servers {
		servers = append(servers, s)
	}
	r.mu.Unlock()
	// Whatever is starting or pinned gives up first, so nothing here waits
	// for it.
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
func (r *Runtime[S]) server(spec S) (*server[S], error) {
	if err := spec.Check(); err != nil {
		return nil, err
	}
	filled := spec.Filled()
	port := filled.ListenPort()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, ErrShuttingDown
	}
	for id, other := range r.servers {
		if id == spec.Key() {
			continue
		}
		other.mu.Lock()
		taken := other.proc != nil && other.spec.ListenPort() == port
		other.mu.Unlock()
		if taken {
			return nil, fmt.Errorf("port %d is in use by the %s provider %s. Give each provider its own port in Settings > Providers", port, r.kind.Name(), id)
		}
	}
	s := r.servers[spec.Key()]
	if s == nil {
		s = &server[S]{rt: r, id: spec.Key(), spec: filled, status: Status{State: Stopped}, prep: make(chan struct{}, 1)}
		r.servers[spec.Key()] = s
	}
	return s, nil
}

// bringUp makes the server ready for spec: started, then readied by the
// kind. The caller holds prep.
func (s *server[S]) bringUp(ctx context.Context, spec S) error {
	s.mu.Lock()
	ready := s.ready && s.proc != nil && s.proc.Running() && s.spec.SameServer(spec)
	s.mu.Unlock()
	if ready {
		return nil
	}
	if err := s.start(ctx, spec); err != nil {
		return err
	}
	s.mu.Lock()
	proc := s.proc
	s.mu.Unlock()
	st, err := s.rt.kind.Ready(ctx, BaseURL(spec.ListenPort()), spec, proc, s.set)
	if err != nil {
		return err
	}
	st.State = Ready
	s.mu.Lock()
	s.ready = true
	s.setLocked(st)
	s.mu.Unlock()
	return nil
}

// start makes sure a server with spec's settings is running and answering.
// A running server with other settings and no sessions is restarted.
func (s *server[S]) start(ctx context.Context, spec S) error {
	s.mu.Lock()
	running := s.proc != nil && s.proc.Running()
	same := s.spec.SameServer(spec)
	busy := s.refs > 0
	was := s.spec
	s.mu.Unlock()
	if running && same {
		return nil
	}
	if running && busy {
		return s.rt.kind.Busy(was, spec)
	}
	s.stop()
	program, err := s.rt.kind.Find(spec)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.spec = spec
	s.setLocked(Status{State: Starting})
	s.mu.Unlock()
	base := BaseURL(spec.ListenPort())
	switch s.taken(ctx, base, spec.ListenPort()) {
	case heldByServer:
		// Most often one a Flockdeck stopped without running Go left behind
		// on Linux or macOS, where nothing ends it with Flockdeck.
		name := s.rt.kind.Name()
		return fmt.Errorf("%s is already answering on port %d, and this Flockdeck did not start it: it may be one left running when Flockdeck last stopped unexpectedly. Stop it, or choose another port for this provider in Settings > Providers", name, spec.ListenPort())
	case heldByOther:
		return fmt.Errorf("port %d is already in use by another program. Choose another port for this provider in Settings > Providers", spec.ListenPort())
	}
	name := s.rt.kind.Name()
	proc, err := start(name, program, s.rt.kind.Command(program, spec))
	if err != nil {
		return fmt.Errorf("could not start %s: %w", name, err)
	}
	s.mu.Lock()
	s.proc = proc
	s.mu.Unlock()
	go s.watch(proc)
	return s.waitAnswering(ctx, base, proc)
}

// watch notices the server ending when Flockdeck did not stop it.
func (s *server[S]) watch(proc *Process) {
	defer guard.Recover("watching a local model server")
	<-proc.Exited()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.proc != proc {
		return
	}
	s.proc = nil
	s.ready = false
	// Sessions on it would fail each turn from now: it is started again for
	// them, unless it stopped as soon as it was started again.
	again := s.refs > 0 && time.Since(s.restarted) >= restartEvery && s.rt.ctx.Err() == nil
	name := s.rt.kind.Name()
	why := name + " stopped by itself"
	if last := proc.LastLine(); last != "" {
		why += " (it said: " + last + ")"
	}
	switch {
	case again:
		s.restarted = time.Now()
		s.setLocked(Status{State: Starting, Reason: why + ". Starting it again for the sessions using it."})
		go s.restart()
	case s.refs > 0:
		s.setLocked(Status{State: Refused, Reason: why + ", again within a minute of starting. Its sessions cannot go on until it runs: check " + name + ", then restart them."})
	default:
		s.setLocked(Status{State: Stopped, Reason: why + ". It starts again with the next session."})
	}
}

// restart starts the server again for the sessions still using it, after
// it stopped by itself.
func (s *server[S]) restart() {
	defer guard.Recover("starting a local model server again")
	ctx, cancel := s.rt.Bound(context.Background())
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
		reason, code := s.rt.kind.Explain(err)
		s.set(Status{State: Refused, Reason: s.rt.kind.Name() + " stopped by itself and could not be started again. " + reason, Code: code})
	}
}

// holder is what holds a server's port before it is started.
type holder int

const (
	heldByNone   holder = iota
	heldByServer        // a server of the same kind answers there
	heldByOther         // a program that is not one
)

// taken says what not ours holds port, so our server would fail to listen
// there.
func (s *server[S]) taken(ctx context.Context, base string, port int) holder {
	if s.probe(ctx, base) == nil {
		return heldByServer
	}
	l, err := net.Listen("tcp", HostPort(port))
	if err != nil {
		return heldByOther
	}
	_ = l.Close()
	return heldByNone
}

// probe asks the server once, briefly, whether it answers.
func (s *server[S]) probe(ctx context.Context, base string) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	return s.rt.kind.Probe(ctx, base)
}

// waitAnswering asks the server until it answers, it exits, or the start
// timeout passes.
func (s *server[S]) waitAnswering(ctx context.Context, base string, proc *Process) error {
	ctx, cancel := context.WithTimeout(ctx, s.rt.opts.StartTimeout)
	defer cancel()
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		if s.probe(ctx, base) == nil {
			return nil
		}
		select {
		case <-proc.Exited():
			return proc.ExitError()
		case <-ctx.Done():
			return fmt.Errorf("%s did not answer within %s", s.rt.kind.Name(), s.rt.opts.StartTimeout)
		case <-tick.C:
		}
	}
}

// fail records err as the reason the provider was refused and stops the
// server, unless sessions are still using it: then their server stays as it
// is and only the caller hears of err. The caller holds prep.
func (s *server[S]) fail(err error) {
	s.mu.Lock()
	inUse := s.refs > 0
	s.mu.Unlock()
	if inUse {
		return
	}
	s.stop()
	reason, code := s.rt.kind.Explain(err)
	s.set(Status{State: Refused, Reason: reason, Code: code})
}

// stop ends the server now. The caller holds prep.
func (s *server[S]) stop() {
	s.mu.Lock()
	proc := s.proc
	s.proc = nil
	s.ready = false
	s.mu.Unlock()
	if proc == nil {
		return
	}
	proc.Stop()
	s.set(Status{State: Stopped})
}

// cancelIdle cancels a pending idle stop.
func (s *server[S]) cancelIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	s.idleGen++
}

// idleIfUnused schedules the idle stop when no session uses the server.
func (s *server[S]) idleIfUnused() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs == 0 {
		s.scheduleIdleLocked()
	}
}

// scheduleIdleLocked schedules the stop of a server no session uses: after
// the idle timeout, or at once, stopped or not, for a removed provider.
func (s *server[S]) scheduleIdleLocked() {
	if s.proc == nil && !s.gone {
		return
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	s.idleGen++
	gen := s.idleGen
	wait := s.spec.Idle()
	if s.gone {
		wait = 0
	}
	s.idle = s.rt.opts.AfterFunc(wait, func() { s.idleStop(gen) })
}

// idleStop stops the server if nothing has used it since the stop was
// scheduled.
func (s *server[S]) idleStop(gen int) {
	// The idle timer runs this in a goroutine of its own.
	defer guard.Recover("stopping an idle local model server")
	_ = s.lock(context.Background())
	defer s.unlock()
	s.mu.Lock()
	current := gen == s.idleGen && s.refs == 0 && !s.pinned
	if current {
		s.idle = nil
	}
	// A Prepare waiting for prep finds the server dropped, and is refused.
	drop := current && s.gone
	s.dropped = s.dropped || drop
	s.mu.Unlock()
	if current {
		s.stop()
	}
	if drop {
		s.rt.drop(s)
	}
}

func (s *server[S]) set(st Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setLocked(st)
}

func (s *server[S]) setLocked(st Status) {
	if st == s.status {
		return
	}
	s.status = st
	if f := s.rt.opts.Changed; f != nil {
		f(s.id, st)
	}
}
