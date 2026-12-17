package localserver

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/sysproc"
	"github.com/jmwri/flockdeck/internal/tail"
)

// Command is how a kind of server is started.
type Command struct {
	Args []string
	Env  []string
	// Dir is the working folder, "" for Flockdeck's own.
	Dir string
	// Also hears everything the program prints, beside the tail kept for
	// messages. It may be nil.
	Also io.Writer
}

// stopGrace is how long a stopped server and what it started are given to
// be gone.
const stopGrace = 5 * time.Second

// tailSize is how much of a server's output is kept for messages.
const tailSize = 2048

// Process is a running server, held in a process tree (a job object on
// Windows) that ends with Flockdeck even if Flockdeck crashes.
type Process struct {
	name   string
	cmd    *exec.Cmd
	tree   *proctree.Tree
	exited chan struct{}
	output *tail.Writer
	also   io.Writer
	once   sync.Once
}

// start runs program with c, as the server called name.
func start(name, program string, c Command) (*Process, error) {
	cmd := exec.Command(program, c.Args...)
	cmd.Env = c.Env
	cmd.Dir = c.Dir
	out := &tail.Writer{Size: tailSize}
	var w io.Writer = out
	if c.Also != nil {
		w = io.MultiWriter(out, c.Also)
	}
	cmd.Stdout, cmd.Stderr = w, w
	sysproc.NoWindow(cmd)
	tree, err := proctree.Start(cmd)
	if err != nil {
		return nil, err
	}
	p := &Process{name: name, cmd: cmd, tree: tree, exited: make(chan struct{}), output: out, also: c.Also}
	go func() {
		defer close(p.exited)
		defer guard.Recover("waiting for a local model server")
		_ = cmd.Wait()
	}()
	return p, nil
}

// Stop ends the server and what it started, and waits for it within
// stopGrace. A second Stop does nothing.
func (p *Process) Stop() {
	p.once.Do(func() { p.tree.End(p.cmd.Process, p.exited, stopGrace) })
}

// Kill ends the server at once, as a crash would, without Flockdeck
// stopping it.
func (p *Process) Kill() error { return p.cmd.Process.Kill() }

// Exited is closed once the server has ended.
func (p *Process) Exited() <-chan struct{} { return p.exited }

// Running says the server has not ended.
func (p *Process) Running() bool {
	select {
	case <-p.exited:
		return false
	default:
		return true
	}
}

// Also is the writer the server's Command named, which heard its output.
func (p *Process) Also() io.Writer { return p.also }

// LastLine is the last line the server printed with text on it, with the
// home folder and control characters taken out.
func (p *Process) LastLine() string { return Redact(lastLine(p.output.String())) }

// ExitError says how the server ended, with the last of what it printed.
func (p *Process) ExitError() error {
	msg := p.name + " stopped"
	if p.cmd.ProcessState != nil {
		msg += " (" + p.cmd.ProcessState.String() + ")"
	}
	if last := p.LastLine(); last != "" {
		msg += ": " + last
	}
	return errors.New(msg)
}

// lastLine is the last line of out with text on it.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// maxShown is the most of a server's line a status shows.
const maxShown = 300

// Redact is text as a status may show it: paths under the home folder
// start with ~, control characters go, and it is clipped. A server may
// print the paths of the files it was given.
func Redact(line string) string {
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		line = strings.ReplaceAll(line, home, "~")
	}
	line = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, line)
	if r := []rune(line); len(r) > maxShown {
		line = string(r[:maxShown]) + "..."
	}
	return line
}
