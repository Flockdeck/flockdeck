package ollama

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/procstat"
	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/sysproc"
	"github.com/jmwri/flockdeck/internal/tail"
)

// Find returns the path of the ollama program: on PATH first, then where
// the Windows installer puts it. It never installs anything.
func Find() (string, error) {
	if path, err := exec.LookPath("ollama"); err == nil {
		return path, nil
	}
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			path := filepath.Join(dir, "Programs", "Ollama", "ollama.exe")
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return path, nil
			}
		}
	}
	return "", ErrNotInstalled
}

// SystemMemory is Memory read from the operating system.
type SystemMemory struct{}

func (SystemMemory) Free() (uint64, error) { return procstat.Free() }

// stopGrace is how long a stopped server and the runners it started are
// given to be gone.
const stopGrace = 5 * time.Second

// serveProcess is a running `ollama serve`, held in a process tree (a job
// object on Windows) that ends with Flockdeck even if Flockdeck crashes.
type serveProcess struct {
	cmd    *exec.Cmd
	tree   *proctree.Tree
	exited chan struct{}
	output *tail.Writer
	// gpus is what it said it found to compute on.
	gpus *gpuLog
	once sync.Once
}

// startServe starts `<program> serve` with env.
func startServe(program string, env []string) (*serveProcess, error) {
	cmd := exec.Command(program, "serve")
	cmd.Env = env
	out := &tail.Writer{Size: tailSize}
	gpus := &gpuLog{}
	both := io.MultiWriter(out, gpus)
	cmd.Stdout, cmd.Stderr = both, both
	sysproc.NoWindow(cmd)
	tree, err := proctree.Start(cmd)
	if err != nil {
		return nil, err
	}
	p := &serveProcess{cmd: cmd, tree: tree, exited: make(chan struct{}), output: out, gpus: gpus}
	go func() {
		_ = cmd.Wait()
		close(p.exited)
	}()
	return p, nil
}

// stop ends the server and what it started, and waits for it within
// stopGrace. A second stop does nothing.
func (p *serveProcess) stop() {
	p.once.Do(func() { p.tree.End(p.cmd.Process, p.exited, stopGrace) })
}

func (p *serveProcess) running() bool {
	select {
	case <-p.exited:
		return false
	default:
		return true
	}
}

// exitError says how the server ended, with the last of what it printed.
func (p *serveProcess) exitError() error {
	msg := "Ollama stopped"
	if p.cmd.ProcessState != nil {
		msg += " (" + p.cmd.ProcessState.String() + ")"
	}
	if last := lastLine(p.output.String()); last != "" {
		msg += ": " + last
	}
	return errors.New(msg)
}

// tailSize is how much of the server's output is kept for error messages.
const tailSize = 2048

// lastLine is the last line of out with text on it.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
