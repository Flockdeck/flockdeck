package term

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aymanbagabas/go-pty"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

const (
	defaultCols, defaultRows = 80, 24
	maxCols, maxRows         = 1000, 500

	// drainGrace is how long the output of a process that has ended is still
	// read before the pseudo-terminal is released. A Windows pseudo console
	// does not report the end of its output by itself.
	drainGrace = 500 * time.Millisecond
	// killGrace is how long Close waits for the process to be gone.
	killGrace = 3 * time.Second
)

// Spec says what to run in a new terminal.
type Spec struct {
	Dir  string
	Argv []string // empty means the user's shell
	Env  []string // the whole environment; nil means the host's
	Cols int      // 0 means 80
	Rows int      // 0 means 24
	// Title is shown for the terminal; empty means the program's name.
	Title string
	// Project is set for a shell a client opened, which Manager.Shells then
	// lists under it.
	Project string
	// Owned is set for a terminal that only what started it closes, as a
	// session's is: a client ends the session instead.
	Owned bool
}

// Term is one process on a pseudo-terminal.
type Term struct {
	id, title string
	owner     *Manager
	// project is Spec.Project, and seq the terminal's place in the order.
	project string
	owned   bool // Spec.Owned
	seq     uint64

	pty  pty.Pty
	cmd  *pty.Cmd
	tree *proctree.Tree
	out  output

	reaped chan struct{} // closed when Wait has returned
	pumped chan struct{} // closed when the output has been read to its end
	done   chan struct{} // closed when the process has ended and its output is in

	exitCode int // set before done is closed

	// mu serialises resizing with releasing the pseudo-terminal: resizing a
	// released Windows pseudo console crashes the whole process.
	mu         sync.Mutex
	cols, rows int
	sizedBy    string // the window that set cols and rows; see proto.TermResizeParams
	released   bool

	closeOnce sync.Once

	// Typing queued by Input, written by one goroutine while there is some.
	inMu    sync.Mutex
	queued  []byte
	writing bool
}

func clampSize(cols, rows int) (int, int) {
	if cols <= 0 {
		cols = defaultCols
	}
	if rows <= 0 {
		rows = defaultRows
	}
	return min(cols, maxCols), min(rows, maxRows)
}

func invalid(format string, args ...any) error {
	return &proto.Error{Code: proto.CodeInvalid, Message: fmt.Sprintf(format, args...)}
}

func start(id string, spec Spec) (*Term, error) {
	if spec.Dir == "" {
		return nil, invalid("no folder was named for the terminal")
	}
	if fi, err := os.Stat(spec.Dir); errors.Is(err, fs.ErrNotExist) || (err == nil && !fi.IsDir()) {
		return nil, &proto.Error{Code: proto.CodeNotFound, Message: "the folder " + spec.Dir + " does not exist"}
	}
	argv := spec.Argv
	if len(argv) == 0 {
		argv = shell()
	}
	// go-pty looks a relative name up in Dir rather than on PATH.
	exe, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, &proto.Error{Code: proto.CodeNotFound, Message: argv[0] + " was not found on PATH"}
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return nil, err
	}
	title := spec.Title
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(argv[0]), filepath.Ext(argv[0]))
	}
	cols, rows := clampSize(spec.Cols, spec.Rows)

	p, err := pty.New()
	if err != nil {
		return nil, fmt.Errorf("term: open pty: %w", err)
	}
	if err := p.Resize(cols, rows); err != nil {
		p.Close()
		return nil, fmt.Errorf("term: size pty: %w", err)
	}
	cmd, err := command(p, exe, argv[1:])
	if err != nil {
		p.Close()
		return nil, err
	}
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	if cmd.Env == nil {
		cmd.Env = hostEnv()
	}
	// So that `flockdeck remote pair` can tell it is in an IDE terminal.
	cmd.Env = append(slices.Clip(cmd.Env), Marker+"=1")
	// A batch file that cmd.exe runs (claude.cmd, say) must not find its bare
	// program names in the folder, which is a checkout. Not for a shell the
	// user types into.
	if ext := filepath.Ext(exe); (strings.EqualFold(ext, ".cmd") || strings.EqualFold(ext, ".bat")) && !strings.EqualFold(filepath.Base(cmd.Path), "node.exe") {
		cmd.Env = append(cmd.Env, sysproc.NoCwdSearch)
	}
	if err := sysproc.StartError(runtime.GOOS, spec.Dir, cmd.Start()); err != nil {
		p.Close()
		return nil, fmt.Errorf("term: start %s: %w", argv[0], err)
	}
	t := &Term{
		id: id, title: title, cols: cols, rows: rows,
		project: spec.Project, owned: spec.Owned,
		pty: p, cmd: cmd, tree: proctree.Contain(cmd.Process.Pid),
		out:    output{replay: newRing(proto.TermReplaySize), readers: map[*Reader]struct{}{}},
		reaped: make(chan struct{}),
		pumped: make(chan struct{}),
		done:   make(chan struct{}),
	}
	go t.pump()
	go t.wait()
	return t, nil
}

func (t *Term) pump() {
	defer guard.Recover("reading a terminal")
	defer close(t.pumped)
	buf := make([]byte, 32<<10)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			t.out.publish(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (t *Term) wait() {
	defer guard.Recover("waiting for a terminal")
	_ = t.cmd.Wait()
	t.exitCode = -1
	if st := t.cmd.ProcessState; st != nil {
		t.exitCode = st.ExitCode()
	}
	close(t.reaped)
	select {
	case <-t.pumped:
	case <-time.After(drainGrace):
	}
	t.release()
	select {
	case <-t.pumped:
	case <-time.After(drainGrace):
	}
	t.out.end()
	close(t.done)
}

// release closes the pseudo-terminal, once.
func (t *Term) release() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.released {
		t.released = true
		_ = t.pty.Close()
	}
}

// ID names the terminal.
func (t *Term) ID() string { return t.id }

// PID is the process the terminal was started with.
func (t *Term) PID() int { return t.cmd.Process.Pid }

// Done is closed once the process has ended and its output has been read.
func (t *Term) Done() <-chan struct{} { return t.done }

// ExitCode is the process's exit code, valid once Done is closed. It is -1 when
// there is none, as for a process ended by a signal.
func (t *Term) ExitCode() int {
	select {
	case <-t.done:
		return t.exitCode
	default:
		return -1
	}
}

// Info describes the terminal as clients see it.
func (t *Term) Info() proto.Terminal {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info()
}

// info is Info for a caller that holds t.mu.
func (t *Term) info() proto.Terminal {
	return proto.Terminal{ID: t.id, Title: t.title, Cols: t.cols, Rows: t.rows, SizedBy: t.sizedBy}
}

// AttachBudget returns a reader of the terminal's output, starting with at
// most the last proto.TermReplaySize bytes of it, and how many bytes of earlier
// output that is. What the reader holds counts against budget; a nil budget
// refuses nothing. A remote device's reader, on a slow link, starts with a
// shorter replay and is given the latest output when it falls far behind;
// another is dropped.
func (t *Term) AttachBudget(budget Budget, remote bool) (*Reader, int, error) {
	return t.out.attach(budget, remote)
}

// Follow returns a reader of the terminal's output from what it writes next,
// without the replay. What the reader holds counts against budget.
func (t *Term) Follow(budget Budget) *Reader { return t.out.follow(budget) }

// Rename gives the terminal the title clients show for it. The host keeps it
// in memory, as long as the terminal: a shell does not outlive the host.
func (t *Term) Rename(title string) proto.Terminal {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.title = title
	return t.info()
}

// name is the terminal's title, for its messages.
func (t *Term) name() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.title
}

func (t *Term) gone() error {
	return &proto.Error{Code: proto.CodeNotFound, Message: "the process in " + t.name() + " has ended"}
}

// Print shows text in the terminal as if the process wrote it; nothing is
// typed into the process.
func (t *Term) Print(text string) { t.out.publish([]byte(text)) }

// Write types into the terminal. It can block while the process is not reading.
func (t *Term) Write(p []byte) (int, error) {
	select {
	case <-t.reaped:
		return 0, t.gone()
	default:
	}
	n, err := t.pty.Write(p)
	if err != nil {
		return n, t.gone()
	}
	return n, nil
}

// maxInput is the most typing held for a process that is not reading.
const maxInput = 1 << 20

// Input types into the terminal without waiting for the process to read: what
// it has not taken is written in order behind the caller's back.
func (t *Term) Input(p []byte) error {
	select {
	case <-t.reaped:
		return t.gone()
	default:
	}
	t.inMu.Lock()
	defer t.inMu.Unlock()
	if len(t.queued)+len(p) > maxInput {
		return &proto.Error{Code: proto.CodeTooLarge, Message: t.name() + " has stopped accepting input"}
	}
	t.queued = append(t.queued, p...)
	if !t.writing {
		t.writing = true
		go t.drain()
	}
	return nil
}

func (t *Term) drain() {
	defer guard.Recover("draining a terminal")
	for {
		t.inMu.Lock()
		p := t.queued
		t.queued = nil
		t.writing = len(p) > 0
		t.inMu.Unlock()
		if len(p) == 0 {
			return
		}
		// A failure means the process has gone; Close releases a blocked write.
		_, _ = t.Write(p)
	}
}

// windowTag is what a window may call itself in term.resize: it is kept and
// sent to every window, so it is short and plain. A window uses a UUID.
var windowTag = regexp.MustCompile(`^[\w-]{0,64}$`)

// Resize sets the terminal's size, and by, the window that set it. changed
// says whether either is new; then tell, if not nil, is given the terminal as
// it now is before any other resize can change it, so that the windows are
// told the sizes in the order they were set. It does nothing once the process
// has ended.
func (t *Term) Resize(cols, rows int, by string, tell func(proto.Terminal)) (changed bool, err error) {
	if cols <= 0 || rows <= 0 {
		return false, invalid("a terminal cannot be %d by %d", cols, rows)
	}
	if !windowTag.MatchString(by) {
		return false, invalid("a window names itself in up to 64 letters, digits, - and _")
	}
	cols, rows = clampSize(cols, rows)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.released || (cols == t.cols && rows == t.rows && by == t.sizedBy) {
		return false, nil
	}
	if cols != t.cols || rows != t.rows {
		if err := t.pty.Resize(cols, rows); err != nil {
			return false, fmt.Errorf("term: resize: %w", err)
		}
		t.cols, t.rows = cols, rows
	}
	t.sizedBy = by
	if tell != nil {
		tell(t.info())
	}
	return true, nil
}

// EndCommand ends everything the shell started, and leaves the shell, with
// its output, running. It returns once they are gone, or after a few seconds.
func (t *Term) EndCommand() { t.tree.EndChildren(t.cmd.Process, t.reaped, killGrace) }

// Close ends the process and everything it started, and removes the terminal
// from its Manager. It returns once the process is gone, or after a few
// seconds. A second Close waits for the first.
func (t *Term) Close() error {
	t.closeOnce.Do(func() {
		// Also after the process has exited: what it left running is only
		// found through the tree.
		t.tree.End(t.cmd.Process, t.reaped, killGrace)
		t.release()
		if t.owner != nil {
			t.owner.forget(t.id)
		}
	})
	return nil
}
