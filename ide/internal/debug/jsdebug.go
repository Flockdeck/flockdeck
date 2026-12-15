package debug

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/cmdline"
	"github.com/jmwri/flockdeck/ide/proto"
)

// NodeLaunch is what js-debug is asked to launch: a program that runs
// JavaScript or TypeScript under Node.js, and its arguments.
type NodeLaunch struct {
	Program string
	Args    []string
}

// nodePrograms are the programs a run configuration may start under js-debug.
var nodePrograms = []string{"node", "npm", "npx", "pnpm", "yarn", "tsx", "ts-node"}

// ParseNode reads a run configuration's command as one of nodePrograms with
// plain arguments. Anything else is refused with what can be debugged.
func ParseNode(command string) (NodeLaunch, error) {
	words, err := cmdline.Words(command)
	if err != nil {
		return NodeLaunch{}, err
	}
	if len(words) == 0 || !slices.Contains(nodePrograms, words[0]) {
		return NodeLaunch{}, fmt.Errorf("a Node.js program is debugged from a node, npm, npx, pnpm, yarn, tsx or ts-node command")
	}
	return NodeLaunch{Program: words[0], Args: words[1:]}, nil
}

// jsDebug debugs a Node.js program with js-debug's DAP server, which listens
// itself: the host connects to it. Each process of the program is a child
// session the server asks for, child processes included.
type jsDebug struct {
	// start is what starts the server, before its address.
	start  []string
	launch NodeLaunch
}

func (j jsDebug) Open() (Link, string, error) {
	a, err := serveAt()
	if err != nil {
		return nil, "", err
	}
	return &dialer{address: a, done: make(chan struct{})}, cmdline.Line(typedShell, j.start[0], append(slices.Clone(j.start[1:]), a.args...)), nil
}

// Launch runs the program in js-debug's own console, its output coming as
// events, as there is no terminal for js-debug to start it in. The source
// maps of the checkout's files are followed, so a breakpoint in TypeScript is
// placed in the JavaScript it became.
//
// js-debug walks each outFiles folder as it is named, but matches source
// maps against resolveSourceMapLocations as micromatch globs, escaping only
// the part that is __workspaceFolder. Naming the checkout there keeps a
// folder such as "app (2)" or "[work]" literal.
func (j jsDebug) Launch(dir, at string) map[string]any {
	return map[string]any{
		"type": "pwa-node", "request": "launch", "name": "Flockdeck", "__workspaceFolder": dir,
		"runtimeExecutable": j.launch.Program, "runtimeArgs": append([]string{}, j.launch.Args...), "cwd": at,
		"console": "internalConsole", "outputCapture": "std", "autoAttachChildProcesses": true,
		"outFiles":                  []string{filepath.Join(dir, "**", "*.(m|c|)js"), "!**/node_modules/**"},
		"resolveSourceMapLocations": []string{filepath.Join(dir, "**"), "!**/node_modules/**"},
	}
}

func (jsDebug) ID() string { return "pwa-node" }

// WatchContext is hover, in which js-debug has V8 refuse an expression with
// side effects.
func (jsDebug) WatchContext() string { return "hover" }

func (jsDebug) Children() bool { return true }

// LaunchWithin is a start: js-debug answers the launch once it has started
// the program, which builds nothing first.
func (jsDebug) LaunchWithin() time.Duration { return time.Minute }

// address is where an adapter that listens itself is told to listen: the
// path the host dials, the adapter's arguments saying the same, and what
// removes what was made for it.
type address struct {
	addr    string
	args    []string
	cleanup func()
}

// dialer reaches an adapter that listens itself.
type dialer struct {
	address
	mu      sync.Mutex
	dialled bool
	done    chan struct{}
	once    sync.Once
}

// retryEvery is how often the first connection is tried.
const retryEvery = 100 * time.Millisecond

// Connect is tried until it succeeds or 10 seconds pass: the adapter may be
// starting, or busy with the connection before.
func (d *dialer) Connect() (io.ReadWriteCloser, error) {
	deadline := time.Now().Add(acceptWithin)
	for {
		conn, err := dial(d.addr, time.Second)
		d.mu.Lock()
		again := d.dialled
		d.dialled = d.dialled || err == nil
		d.mu.Unlock()
		switch {
		case err == nil:
			return conn, nil
		case time.Now().After(deadline) && again:
			return nil, err
		case time.Now().After(deadline):
			return nil, errors.New("js-debug did not start within 10 seconds; check the js-debug path in Settings")
		}
		select {
		case <-d.done:
			return nil, errors.New("the debug session has ended")
		case <-time.After(retryEvery):
		}
	}
}

func (d *dialer) Close() {
	d.once.Do(func() {
		close(d.done)
		if d.cleanup != nil {
			d.cleanup()
		}
	})
}

// jsDebugName is the program js-debug's server is installed as on the PATH.
const jsDebugName = "js-debug-adapter"

// FindJSDebug is what starts js-debug's server: the path set in Settings,
// run under node for its dapDebugServer.js and itself otherwise, or else
// js-debug-adapter on the PATH. Nothing is ever downloaded.
func FindJSDebug(set string, lookPath func(string) (string, error)) ([]string, error) {
	if set != "" {
		if fi, err := os.Stat(set); err != nil || fi.IsDir() {
			return nil, api.Errorf(proto.CodeUnavailable, "js-debug is not at %s; check the js-debug path in Settings", set)
		}
		if strings.EqualFold(filepath.Ext(set), ".js") {
			return []string{"node", set}, nil
		}
		return []string{set}, nil
	}
	if _, err := lookPath(jsDebugName); err == nil {
		return []string{jsDebugName}, nil
	}
	return nil, api.Errorf(proto.CodeUnavailable, "to debug Node.js programs, install js-debug and give the path to its dapDebugServer.js in Settings > Editor, under Debugging")
}
