// Package lsp runs the language servers of the open checkouts: gopls,
// typescript-language-server, basedpyright and, to format Python, ruff. It
// starts one when a file of its language is
// first needed, restarts it twice if it crashes, stops it when it has been
// idle or holds too much memory, and answers the lsp.* methods from it.
package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/redact"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/jmwri/flockdeck/internal/procstat"
	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/sysproc"
	"github.com/jmwri/flockdeck/internal/tail"
)

// Options configures a Manager. A zero field takes the default noted beside it.
type Options struct {
	// Resolve is the directory of a checkout, or an error for one that is not
	// open.
	Resolve   func(proto.CheckoutParams) (string, error)
	Broadcast func(event string, data any)
	Log       *log.Logger

	IdleAfter time.Duration // 10 minutes
	Tick      time.Duration // 5 seconds
	// ScanEvery is how often the tick looks for changes on disk, which lists
	// and stats every file of the language. A look that finds none doubles the
	// wait, up to ten times this, until one does. A request still looks first
	// if the last look is over LookFirst old.
	ScanEvery time.Duration // 30 seconds
	LookFirst time.Duration // 2 seconds
	MaxMemory uint64        // 2 GiB, of one server and its processes
	Memory    func(pid int) uint64
	// Program finds a language's server for the checkout at dir.
	Program func(language, dir string) (path string, args []string, ok bool)
}

const (
	maxRestarts = 2
	// maxServers is how many run at once. The one used longest ago is stopped
	// for another.
	maxServers  = 4
	maxDocs     = 64
	initTimeout = 90 * time.Second
	// A server that has run this long is given its restarts again.
	healthyAfter = 10 * time.Minute
)

type key struct{ project, checkout, language string }

type doc struct {
	text    string
	version int
	owners  map[*api.Conn]bool
}

// proc is one run of a server.
type proc struct {
	rpc     *rpc
	cmd     *exec.Cmd
	tree    *proctree.Tree
	reaped  chan struct{}
	started time.Time
}

type server struct {
	key    key
	params proto.CheckoutParams
	dir    string
	lang   *language

	// All guarded by Manager.mu.
	state   proto.LSPState
	message string
	said    string // what it said last as it failed, for Owners
	run     *proc
	ready   chan struct{} // closed when starting ends, either way
	gen     int           // changes whenever the run in hand is given up
	crashes int
	used    time.Time
	busy    int             // requests waiting for an answer
	lost    int             // sweeps in a row that could not resolve the checkout
	docs    map[string]*doc // by path in the checkout
	diags   map[string][]rawDiagnostic
	offers  capabilities      // what the running server said it can do
	folders []workspaceFolder // the workspace folders the running server was told

	// The last completion list's items that can be resolved, and the
	// list's number, so that a client asks only about the list it shows.
	completions struct {
		items []json.RawMessage
		list  int
	}

	scanMu  sync.Mutex
	seen    map[string]time.Time // modification times, under scanMu
	listed  *listing             // where seen's files are, under scanMu
	scanned time.Time
	quiet   time.Duration // the tick's wait between looks, under scanMu
}

// Manager holds the language servers.
type Manager struct {
	opts Options

	mu      sync.Mutex
	servers map[key]*server
	// formatting lets one file at a time be opened in a formatter's server.
	formatting sync.Mutex
	conns      map[*api.Conn]bool
	closed     bool
	// pointed is the files outside the project that servers named, which External reads.
	pointed pointed
	stop    chan struct{}
	// started wakes the clock when a server starts. With none running the
	// sweep has nothing to stop or scan, and the clock waits for one.
	started chan struct{}
	ending  sync.WaitGroup
}

// New returns a manager. Close it to stop what it started.
func New(opts Options) *Manager {
	if opts.Log == nil {
		opts.Log = log.New(io.Discard, "", 0)
	}
	if opts.Broadcast == nil {
		opts.Broadcast = func(string, any) {}
	}
	if opts.IdleAfter == 0 {
		opts.IdleAfter = 10 * time.Minute
	}
	if opts.Tick == 0 {
		opts.Tick = 5 * time.Second
	}
	if opts.ScanEvery == 0 {
		opts.ScanEvery = 30 * time.Second
	}
	if opts.LookFirst == 0 {
		opts.LookFirst = 2 * time.Second
	}
	if opts.MaxMemory == 0 {
		opts.MaxMemory = 2 << 30
	}
	if opts.Memory == nil {
		opts.Memory = procstat.TreeMemory
	}
	if opts.Program == nil {
		opts.Program = func(name, dir string) (string, []string, bool) {
			l := languageNamed(name)
			p, ok := find(l, dir)
			return p, l.args, ok
		}
	}
	m := &Manager{opts: opts, servers: map[key]*server{}, conns: map[*api.Conn]bool{}, stop: make(chan struct{}), started: make(chan struct{}, 1)}
	m.ending.Add(1)
	go func() {
		defer m.ending.Done()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			<-m.stop
			cancel()
		}()
		guard.Loop(ctx, "the language servers' clock", func(context.Context) { m.tick() })
	}()
	return m
}

// Close stops every server and waits for them to be gone.
func (m *Manager) Close() {
	m.mu.Lock()
	if !m.closed {
		m.closed = true
		close(m.stop)
		for _, s := range m.servers {
			m.giveUp(s, proto.LSPStopped, "")
		}
	}
	m.mu.Unlock()
	m.ending.Wait()
}

// server returns the checkout's server for a language, made if need be. The
// caller holds no lock.
func (m *Manager) server(p proto.CheckoutParams, l *language) (*server, error) {
	dir, err := m.opts.Resolve(p)
	if err != nil {
		return nil, err
	}
	k := key{p.ProjectID, dir, l.name}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.servers[k]
	if s == nil {
		s = &server{
			key: k, params: p, dir: dir, lang: l, state: proto.LSPStopped, used: time.Now(),
			docs: map[string]*doc{}, diags: map[string][]rawDiagnostic{},
		}
		m.servers[k] = s
	}
	return s, nil
}

func (s *server) status() shown {
	return shown{proto.LSPServer{CheckoutParams: s.params, Language: s.lang.name, State: s.state, Server: s.lang.command, Message: s.message}, s.said}
}

// shown is a server's status with what it said last as it failed, which may
// name the Owner's files and folders: a device that only watches reads the
// status without it.
type shown struct {
	proto.LSPServer
	said string
}

// ForRole is the status as role reads it, for api.Server.Broadcast.
func (s shown) ForRole(r proto.Role) any { return s.as(r) }

func (s shown) as(r proto.Role) proto.LSPServer {
	if r == proto.RoleOwner && s.said != "" {
		s.Message += ". It said: " + s.said
	}
	return s.LSPServer
}

// set changes a server's state and tells the clients. The caller holds m.mu.
func (m *Manager) set(s *server, state proto.LSPState, message string) {
	if state != proto.LSPFailed {
		s.said = ""
	}
	if s.state == state && s.message == message {
		return
	}
	s.state, s.message = state, message
	m.opts.Broadcast("lsp.status", s.status())
}

// ensure starts s if it is not running or starting. A failed server is left as
// it is, and so is one sweep has let go of: started, nothing would stop it.
// The caller holds m.mu.
func (m *Manager) ensure(s *server) {
	s.used = time.Now()
	if m.closed || s.state == proto.LSPStarting || s.state == proto.LSPRunning || s.state == proto.LSPFailed || m.servers[s.key] != s {
		return
	}
	program, args, settings, ok := m.prepare(s)
	if !ok {
		return
	}
	m.makeRoom(s)
	m.begin(s, program, args, settings)
}

// prepare finds s's program and its settings for the checkout, or marks s
// missing and says why. The caller holds m.mu.
func (m *Manager) prepare(s *server) (string, []string, map[string]any, bool) {
	missing := func(why string) (string, []string, map[string]any, bool) {
		if s.state != proto.LSPMissing {
			m.opts.Log.Printf("lsp: %s", why)
		}
		m.set(s, proto.LSPMissing, why)
		return "", nil, nil, false
	}
	program, args, ok := m.opts.Program(s.lang.name, s.dir)
	if !ok {
		return missing(s.lang.missing())
	}
	var settings map[string]any
	if s.lang.configure != nil {
		var why string
		if settings, why = s.lang.configure(s.dir); why != "" {
			return missing(why)
		}
	}
	return program, args, settings, true
}

// makeRoom stops the servers used longest ago until another may run. The
// caller holds m.mu.
func (m *Manager) makeRoom(keep *server) {
	for {
		var oldest *server
		n := 0
		for _, s := range m.servers {
			if s != keep && s.run != nil {
				n++
				if oldest == nil || s.used.Before(oldest.used) {
					oldest = s
				}
			}
		}
		if n < maxServers {
			return
		}
		m.giveUp(oldest, proto.LSPStopped, "")
	}
}

// begin runs the program. The caller holds m.mu.
func (m *Manager) begin(s *server, program string, args []string, settings map[string]any) {
	s.gen++
	gen := s.gen
	s.ready = make(chan struct{})
	m.set(s, proto.LSPStarting, "")

	failed := func(err error) {
		m.set(s, proto.LSPFailed, "could not start "+s.lang.command+": "+err.Error())
		closeOnce(s.ready)
	}
	cmd := exec.Command(program, args...)
	cmd.Dir = s.dir
	// An npm shim runs a bare `node`, which cmd.exe would otherwise take from
	// the checkout.
	cmd.Env = append(os.Environ(), sysproc.NoCwdSearch)
	sysproc.NoWindow(cmd)
	// Pipes of our own: a process the server started may hold its output open
	// after it has exited.
	inR, inW, err := os.Pipe()
	if err != nil {
		failed(err)
		return
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		failed(err)
		return
	}
	cmd.Stdin, cmd.Stdout = inR, outW
	stderr := &tail.Writer{Size: 2048}
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	tree, err := proctree.Start(cmd)
	err = sysproc.StartError(runtime.GOOS, cmd.Dir, err)
	inR.Close()
	outW.Close()
	if err != nil {
		inW.Close()
		outR.Close()
		failed(err)
		return
	}
	p := &proc{cmd: cmd, tree: tree, reaped: make(chan struct{}), started: time.Now(), rpc: newRPC(inW)}
	p.rpc.onCall = func(method string, params json.RawMessage) (any, *rpcError) {
		return s.onCall(settings, method, params)
	}
	p.rpc.onNotify = func(method string, params json.RawMessage) { m.onNotify(s, gen, method, params) }
	s.run = p
	select {
	case m.started <- struct{}{}:
	default:
	}

	go func() {
		defer guard.Recover("reading a language server")
		p.rpc.run(outR)
		// A server that has stopped talking is of no use, running or not.
		_ = cmd.Process.Kill()
	}()
	m.ending.Add(1)
	go func() {
		defer guard.Recover("waiting for a language server")
		defer m.ending.Done()
		err := cmd.Wait()
		close(p.reaped)
		p.tree.End(cmd.Process, p.reaped, 3*time.Second)
		p.rpc.close()
		outR.Close()
		m.exited(s, gen, err, stderr.String())
	}()
	go m.initialize(s, gen, p, program)
}

func closeOnce(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func (m *Manager) initialize(s *server, gen int, p *proc, program string) {
	defer guard.Recover("starting a language server")
	ctx, cancel := context.WithTimeout(context.Background(), initTimeout)
	defer cancel()
	var res struct {
		Capabilities capabilities `json:"capabilities"`
	}
	folders := workspaceFolders(s.dir)
	err := p.rpc.call(ctx, "initialize", initParams(s, program, folders), &res)
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.gen != gen {
		return
	}
	if err != nil {
		m.opts.Log.Printf("lsp: %s did not initialize: %v", s.lang.command, err)
		_ = p.cmd.Process.Kill() // counted as a crash when it has gone
		return
	}
	s.offers, s.folders = res.Capabilities, folders
	p.rpc.notify("initialized", struct{}{})
	// Opened before anyone may ask about them.
	for path, d := range s.docs {
		s.didOpen(path, d)
	}
	m.set(s, proto.LSPRunning, "")
	closeOnce(s.ready)
}

// exited is told that a run has ended. One that was given up is of no interest.
func (m *Manager) exited(s *server, gen int, err error, stderr string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.gen != gen || m.closed {
		return
	}
	m.opts.Log.Printf("lsp: %s stopped unexpectedly: %v %s", s.lang.command, err, stderr)
	if time.Since(s.run.started) > healthyAfter {
		s.crashes = 0
	}
	s.crashes++
	s.gen++
	s.run = nil
	m.clear(s)
	// Whoever waits for this run looks again, and finds the next one.
	ready := s.ready
	defer closeOnce(ready)
	if s.crashes > maxRestarts {
		// What the server said last is why, such as a wrong version, which was
		// only in the log. Secrets are taken out, as the log's are.
		s.said = cut(redact.Text(lastLine(stderr)), 300)
		m.set(s, proto.LSPFailed, fmt.Sprintf("%s crashed %d times and was not started again", s.lang.command, s.crashes))
		return
	}
	s.state = proto.LSPStopped
	if program, args, settings, ok := m.prepare(s); ok {
		m.begin(s, program, args, settings)
	}
}

// giveUp stops the run in hand, if any. The caller holds m.mu.
func (m *Manager) giveUp(s *server, state proto.LSPState, message string) {
	s.gen++
	if p := s.run; p != nil {
		s.run = nil
		p.rpc.notify("exit", nil)
		m.ending.Add(1)
		go func() {
			defer guard.Recover("stopping a language server")
			defer m.ending.Done()
			select {
			case <-p.reaped:
			case <-time.After(500 * time.Millisecond):
				p.tree.End(p.cmd.Process, p.reaped, 3*time.Second)
				_ = p.cmd.Process.Kill()
			}
		}()
	}
	m.clear(s)
	if s.state != proto.LSPMissing || state == proto.LSPFailed {
		m.set(s, state, message)
	}
	if s.ready != nil {
		closeOnce(s.ready)
	}
}

// clear takes back the problems a run reported. The caller holds m.mu.
func (m *Manager) clear(s *server) {
	for path := range s.diags {
		m.opts.Broadcast("lsp.diagnostics", s.fileDiagnostics(path, nil))
	}
	clear(s.diags)
}

func (m *Manager) tick() {
	t := time.NewTicker(m.opts.Tick)
	defer t.Stop()
	for {
		if !m.anyRunning() {
			t.Stop()
			select {
			case <-m.stop:
				return
			case <-m.started:
			}
			t.Reset(m.opts.Tick)
		}
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.sweep()
		}
	}
}

// anyRunning says whether a server's process runs.
func (m *Manager) anyRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.servers {
		if s.run != nil {
			return true
		}
	}
	return false
}

// sweep stops what is idle, too large or of a closed project, and looks for
// changes on disk for the servers that have files open.
func (m *Manager) sweep() {
	m.mu.Lock()
	all := make([]*server, 0, len(m.servers))
	for _, s := range m.servers {
		all = append(all, s)
	}
	m.mu.Unlock()
	for _, s := range all {
		// Resolving may run git, so no lock is held for it.
		_, gone := m.opts.Resolve(s.params)
		m.mu.Lock()
		// One failure may be git being busy; a project closed stays closed.
		if gone == nil {
			s.lost = 0
		} else if s.lost++; s.lost >= 2 && m.servers[s.key] == s {
			m.giveUp(s, proto.LSPStopped, "")
			delete(m.servers, s.key)
		}
		if m.closed || gone != nil || s.run == nil {
			m.mu.Unlock()
			continue
		}
		if s.busy == 0 && time.Since(s.used) >= m.opts.IdleAfter {
			m.opts.Log.Printf("lsp: stopping %s, idle", s.lang.command)
			m.giveUp(s, proto.LSPStopped, "")
			m.mu.Unlock()
			continue
		}
		p := s.run
		m.mu.Unlock()
		used := m.opts.Memory(p.cmd.Process.Pid)
		m.mu.Lock()
		over := used > m.opts.MaxMemory && s.run == p
		if over {
			why := s.lang.command + " used too much memory and was stopped"
			m.opts.Log.Printf("lsp: %s: %d MB", why, used>>20)
			m.giveUp(s, proto.LSPFailed, why)
		}
		look := !over && s.state == proto.LSPRunning && len(s.docs) > 0
		m.mu.Unlock()
		if look {
			s.scanMu.Lock()
			wait := max(s.quiet, m.opts.ScanEvery)
			s.scanMu.Unlock()
			if ran, changed := m.scan(context.Background(), s, wait); ran {
				s.scanMu.Lock()
				if !changed {
					s.quiet = min(2*wait, 10*m.opts.ScanEvery)
				}
				s.scanMu.Unlock()
			}
		}
	}
}

// watched is whether a change to this file on disk matters to l.
func watched(l *language, path string) bool {
	base := filepath.Base(path)
	return languageOf(path) == l || slices.Contains(l.markers, base) || base == "go.sum" && l.name == "go"
}

// scan tells a server what changed on disk since it was last told, unless it
// was looked at within age. Claude and git write files the editor never sees,
// and the file watcher sees only the folders a client has open. It says
// whether it looked, and whether it found a change; one found sets the
// tick's looks back to every ScanEvery.
//
// The checkout's files are listed, which runs git for each repository of
// it, only the first time and when a folder of them gained or lost an entry.
// Otherwise each folder is read once, which gives the times of its files:
// in a folder of 30 repositories, listing and asking about each of 19,000
// files took 2.4 seconds every look.
func (m *Manager) scan(ctx context.Context, s *server, age time.Duration) (ran, changed bool) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	if s.seen != nil && time.Since(s.scanned) < age {
		return false, false
	}
	var now map[string]time.Time
	if s.listed != nil {
		now = s.listed.look(s.dir, s.lang)
	}
	if now == nil {
		l, err := list(ctx, s.dir, s.lang)
		if err != nil {
			return false, false
		}
		s.listed = l
		if now = l.look(s.dir, s.lang); now == nil {
			now = map[string]time.Time{}
		}
	}
	changes := []fileChange{}
	add := func(p string, t int) { changes = append(changes, fileChange{s.uri(p), t}) }
	if s.seen != nil {
		for p, at := range now {
			if before, ok := s.seen[p]; !ok {
				add(p, fileCreated)
			} else if !before.Equal(at) {
				add(p, fileChanged)
			}
		}
		for p := range s.seen {
			if _, ok := now[p]; !ok {
				add(p, fileDeleted)
			}
		}
	}
	if len(changes) > 0 {
		s.quiet = 0
	}
	// Repositories cloned into a project folder, or taken away, while the
	// server runs.
	folders := workspaceFolders(s.dir)
	m.mu.Lock()
	defer m.mu.Unlock()
	s.seen, s.scanned = now, time.Now()
	if s.state != proto.LSPRunning {
		return true, len(changes) > 0
	}
	// A server that takes no change keeps the folders it started with.
	if change, refolded := foldersChange(s.folders, folders); refolded && s.offers.folderChanges {
		s.run.rpc.notify("workspace/didChangeWorkspaceFolders", change)
		s.folders = folders
	}
	if len(changes) > 0 {
		s.run.rpc.notify("workspace/didChangeWatchedFiles", map[string]any{"changes": changes})
	}
	return true, len(changes) > 0
}

// lastLine is the last line of out with text on it.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
