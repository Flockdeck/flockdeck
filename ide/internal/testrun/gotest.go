package testrun

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// event is a line of go test -json, as test2json writes it.
type event struct {
	Action     string  `json:"Action"`
	Package    string  `json:"Package"`
	ImportPath string  `json:"ImportPath"` // build-output and build-fail name the package so
	Test       string  `json:"Test"`
	Elapsed    float64 `json:"Elapsed"`
	Output     string  `json:"Output"`
}

// goReader reads go test -json into the tree.
type goReader struct{}

// feed reads one line of go test's output: an event, or text it wrote itself.
func (goReader) feed(t *tree, line string) {
	var e event
	if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &e) != nil || e.Action == "" {
		t.output(&t.loose, line+"\n")
		return
	}
	if e.Package == "" {
		e.Package = e.ImportPath
	}
	if e.Package == "" {
		t.output(&t.loose, e.Output)
		return
	}
	n := t.find(e.Package, goParts(e.Test))
	if n == nil {
		return
	}
	switch e.Action {
	case "start", "run", "cont":
		n.State = proto.TestRunning
	case "pass":
		n.State, n.Elapsed = proto.TestPassed, int(e.Elapsed*1000)
	case "fail", "build-fail":
		n.State, n.Elapsed = proto.TestFailed, int(e.Elapsed*1000)
	case "skip":
		n.State, n.Elapsed = proto.TestSkipped, int(e.Elapsed*1000)
	case "output", "build-output":
		t.output(&n.out, e.Output)
	}
}

func (goReader) end(*tree) {}

// goParts is a go test name's parts: a test, then its subtests.
func goParts(test string) []string {
	if test == "" {
		return nil
	}
	return strings.Split(test, "/")
}

// Exec runs a program on the host's PATH, its tree contained so that Stop
// ends what it started too, such as go test's test binaries or node's test
// processes.
type Exec struct{}

func (Exec) Start(dir, name string, args, env []string) (Proc, error) {
	exe, err := exec.LookPath(name)
	if err != nil {
		return nil, err
	}
	out, in := io.Pipe()
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	sysproc.NoWindow(cmd)
	cmd.Stdout, cmd.Stderr = in, in
	// A process left behind holding the output open is not waited for.
	cmd.WaitDelay = 5 * time.Second
	tree, err := proctree.Start(cmd)
	err = sysproc.StartError(runtime.GOOS, cmd.Dir, err)
	if err != nil {
		return nil, err
	}
	p := &proc{cmd: cmd, tree: tree, out: out, reaped: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		in.Close()
		close(p.reaped)
	}()
	return p, nil
}

type proc struct {
	cmd    *exec.Cmd
	tree   *proctree.Tree
	out    io.Reader
	reaped chan struct{}
	once   sync.Once
}

func (p *proc) Output() io.Reader { return p.out }

func (p *proc) Wait() int {
	<-p.reaped
	// Also after a normal end: nothing the tests started is left running.
	p.end()
	if p.cmd.ProcessState == nil {
		return -1
	}
	return p.cmd.ProcessState.ExitCode()
}

func (p *proc) Stop() { p.end() }

func (p *proc) end() { p.once.Do(func() { p.tree.End(p.cmd.Process, p.reaped, 2*time.Second) }) }
