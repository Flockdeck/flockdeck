package testrun

import (
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Go runs the go command on the host's PATH, its tree contained so that Stop
// ends the test binaries it started too.
type Go struct{}

func (Go) Start(dir string, args []string) (Proc, error) {
	exe, err := exec.LookPath("go")
	if err != nil {
		return nil, err
	}
	out, in := io.Pipe()
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	sysproc.NoWindow(cmd)
	cmd.Stdout, cmd.Stderr = in, in
	// A process left behind holding the output open is not waited for.
	cmd.WaitDelay = 5 * time.Second
	tree, err := proctree.Start(cmd)
	if err != nil {
		return nil, err
	}
	p := &goProc{cmd: cmd, tree: tree, out: out, reaped: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		in.Close()
		close(p.reaped)
	}()
	return p, nil
}

type goProc struct {
	cmd    *exec.Cmd
	tree   *proctree.Tree
	out    io.Reader
	reaped chan struct{}
	once   sync.Once
}

func (p *goProc) Output() io.Reader { return p.out }

func (p *goProc) Wait() int {
	<-p.reaped
	// Also after a normal end: nothing the tests started is left running.
	p.end()
	if p.cmd.ProcessState == nil {
		return -1
	}
	return p.cmd.ProcessState.ExitCode()
}

func (p *goProc) Stop() { p.end() }

func (p *goProc) end() { p.once.Do(func() { p.tree.End(p.cmd.Process, p.reaped, 2*time.Second) }) }
