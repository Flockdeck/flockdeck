package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The lines the desktop app logs once it has connected and once its tray is
// up. ide/cmd/flockdeck-app logs them; it is its own module, so they are
// written out in both places.
const (
	connectedLine = "tray: connected to the host"
	startedLine   = "flockdeck-app: started in the tray"
)

// Process is a program started by a Launcher.
type Process interface {
	// Done is closed once the program has ended.
	Done() <-chan struct{}
	// Err is why it ended, nil for exit code 0. It is read after Done.
	Err() error
	Kill()
}

// Launcher starts the programs: the real ones in CI, stand-ins in tests.
type Launcher interface {
	// Start starts name with env added to its environment, writing its
	// output to out.
	Start(name string, args, env []string, out io.Writer) (Process, error)
	// Run runs name to its end and returns its standard output and exit code.
	Run(ctx context.Context, name string, args, env []string) (stdout []byte, code int, err error)
}

// run is one smoke run.
type run struct {
	launch    Launcher
	host, app string
	env       []string
	dir       string // the state directory the host and app share

	hostOut, appOut, doctorOut lockedBuffer
}

func newRun(l Launcher, goos, host, app, base string) *run {
	env, config := configEnv(goos, base)
	return &run{launch: l, host: host, app: app, env: env, dir: filepath.Join(config, state.DirName)}
}

// configEnv is the environment that gives the host and the app base as their
// config directory, as os.UserConfigDir finds it on goos, and that directory.
// The daily update check is off too.
func configEnv(goos, base string) (env []string, config string) {
	env = []string{"FLOCKDECK_UPDATE=off"}
	switch goos {
	case "windows":
		config = filepath.Join(base, "config")
		env = append(env, "APPDATA="+config)
	case "darwin":
		home := filepath.Join(base, "home")
		config = filepath.Join(home, "Library", "Application Support")
		env = append(env, "HOME="+home)
	default:
		config = filepath.Join(base, "config")
		env = append(env, "XDG_CONFIG_HOME="+config, "HOME="+filepath.Join(base, "home"))
	}
	return env, config
}

// smoke starts the host, then the app against it, checks each step, and
// quits both.
func (r *run) smoke(ctx context.Context) error {
	host, err := r.launch.Start(r.host, []string{"serve"}, r.env, &r.hostOut)
	if err != nil {
		return fmt.Errorf("start the host: %w", err)
	}
	defer host.Kill()
	page, err := r.waitHost(ctx, host)
	if err != nil {
		return err
	}

	app, err := r.launch.Start(r.app, []string{"--background"}, r.env, &r.appOut)
	if err != nil {
		return fmt.Errorf("start the desktop app: %w", err)
	}
	defer app.Kill()
	for _, line := range []string{connectedLine, startedLine} {
		if err := r.waitLine(ctx, app, line); err != nil {
			return err
		}
	}

	if err := r.doctor(ctx); err != nil {
		return err
	}

	if err := quitHost(ctx, page); err != nil {
		return err
	}
	for _, p := range []struct {
		name string
		p    Process
	}{{"the host", host}, {"the desktop app", app}} {
		select {
		case <-p.p.Done():
			if err := p.p.Err(); err != nil {
				return fmt.Errorf("%s did not quit cleanly: %w", p.name, err)
			}
		case <-ctx.Done():
			return fmt.Errorf("%s did not quit after the host was quit", p.name)
		}
	}
	return nil
}

// waitHost waits for the host to answer at the address host.json gives.
func (r *run) waitHost(ctx context.Context, host Process) (string, error) {
	for {
		if page, ok := desk.URL(r.dir); ok {
			return page, nil
		}
		select {
		case <-host.Done():
			return "", fmt.Errorf("the host ended before it answered: %v", host.Err())
		case <-ctx.Done():
			return "", errors.New("the host did not answer")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// waitLine waits for the app to log line.
func (r *run) waitLine(ctx context.Context, app Process, line string) error {
	for !strings.Contains(r.appOut.String(), line) {
		select {
		case <-app.Done():
			return fmt.Errorf("the desktop app ended before it logged %q: %v", line, app.Err())
		case <-ctx.Done():
			return fmt.Errorf("the desktop app did not log %q", line)
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil
}

// doctor runs flockdeck doctor --json, which exits 1 when a check fails, as
// some do on a CI runner, and checks that it prints a report.
func (r *run) doctor(ctx context.Context) error {
	out, code, err := r.launch.Run(ctx, r.host, []string{"doctor", "--json"}, r.env)
	r.doctorOut.Write(out)
	if err != nil {
		return fmt.Errorf("run flockdeck doctor --json: %w", err)
	}
	if code != 0 && code != 1 {
		return fmt.Errorf("flockdeck doctor --json exited %d", code)
	}
	var report proto.DoctorReport
	if err := json.Unmarshal(out, &report); err != nil {
		return fmt.Errorf("flockdeck doctor --json printed no report: %w", err)
	}
	if len(report.Checks) == 0 {
		return errors.New("flockdeck doctor --json reported no checks")
	}
	return nil
}

// quitHost asks the host to quit, as the window's Quit does. The app, with no
// window open, quits once it sees the host was quit.
func quitHost(ctx context.Context, page string) error {
	c, err := desk.Dial(ctx, page, "appsmoke")
	if err != nil {
		return fmt.Errorf("connect to the host: %w", err)
	}
	defer c.Close()
	if err := c.Call(ctx, "host.quit", proto.Empty{}, nil); err != nil {
		return fmt.Errorf("quit the host: %w", err)
	}
	return nil
}

// dump prints what the host and the app wrote, and the host's log.
func (r *run) dump(w io.Writer) {
	hostLog, err := os.ReadFile(filepath.Join(r.dir, "logs", "host.log"))
	if err != nil {
		hostLog = []byte(err.Error())
	}
	for _, part := range []struct{ name, text string }{
		{"host output", r.hostOut.String()},
		{"host.log", string(hostLog)},
		{"desktop app output", r.appOut.String()},
		{"flockdeck doctor --json", r.doctorOut.String()},
	} {
		fmt.Fprintf(w, "----- %s -----\n%s\n", part.name, strings.TrimRight(part.text, "\n"))
	}
}

// lockedBuffer is a buffer a program writes to while the run reads it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
