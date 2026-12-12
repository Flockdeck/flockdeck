package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

// TestMain keeps these tests off the real config directory. See
// docs/testing.md.
func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// fakeProcess is a stand-in program that ends when told.
type fakeProcess struct {
	once sync.Once
	done chan struct{}
	err  error
}

func newProcess() *fakeProcess               { return &fakeProcess{done: make(chan struct{})} }
func (p *fakeProcess) Done() <-chan struct{} { return p.done }
func (p *fakeProcess) Err() error            { return p.err }
func (p *fakeProcess) Kill()                 { p.end(errors.New("killed")) }
func (p *fakeProcess) end(err error) {
	p.once.Do(func() { p.err = err; close(p.done) })
}

// fakeLauncher starts a real API server in place of the host, which writes
// host.json and marks the quit as the host does, and a goroutine in place of
// the app, which follows the host as the app does.
type fakeLauncher struct {
	t   *testing.T
	dir string
	// silent keeps the app from logging that it connected.
	silent bool
	// appExit is how the app ends after the host is quit.
	appExit error
	doctor  string
}

func (l *fakeLauncher) Start(name string, args, env []string, out io.Writer) (Process, error) {
	p := newProcess()
	switch name {
	case "host":
		l.startHost(p)
	case "app":
		go l.runApp(p, out)
	default:
		return nil, fmt.Errorf("no program %s", name)
	}
	return p, nil
}

func (l *fakeLauncher) startHost(p *fakeProcess) {
	srv := api.New(api.Options{Version: "v1.0.14"})
	ts := httptest.NewUnstartedServer(nil)
	srv.Handle("host.quit", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Empty, error) {
		if err := desk.MarkQuit(l.dir); err != nil {
			return proto.Empty{}, err
		}
		time.AfterFunc(50*time.Millisecond, func() { go ts.Close(); p.end(nil) })
		return proto.Empty{}, nil
	}))
	mux := http.NewServeMux()
	mux.Handle(proto.WSPath, srv)
	mux.Handle(state.ProofPath, state.ProofHandler(srv.Token()))
	ts.Config.Handler = mux
	ts.Start()
	l.t.Cleanup(ts.Close)
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		l.t.Fatal(err)
	}
	addr := strings.TrimPrefix(ts.URL, "http://")
	if err := state.WriteHost(l.dir, state.HostInfo{Addr: addr, Token: srv.Token()}); err != nil {
		l.t.Fatal(err)
	}
}

func (l *fakeLauncher) runApp(p *fakeProcess, out io.Writer) {
	page, ok := desk.URL(l.dir)
	if !ok {
		p.end(errors.New("no host"))
		return
	}
	c, err := desk.Dial(context.Background(), page, "flockdeck-app test")
	if err != nil {
		p.end(err)
		return
	}
	c.Close()
	if !l.silent {
		fmt.Fprintln(out, connectedLine)
	}
	fmt.Fprintln(out, startedLine)
	for !desk.Quit(l.dir) {
		select {
		case <-p.done:
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	p.end(l.appExit)
}

func (l *fakeLauncher) Run(_ context.Context, name string, args, _ []string) ([]byte, int, error) {
	if name != "host" || strings.Join(args, " ") != "doctor --json" {
		return nil, 0, fmt.Errorf("unexpected %s %v", name, args)
	}
	return []byte(l.doctor), 1, nil
}

func report(t *testing.T) string {
	b, err := json.Marshal(proto.DoctorReport{Version: "v1.0.14", Checks: []proto.DoctorCheck{{Name: "Claude Code", Status: proto.DoctorFail}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func smokeWith(t *testing.T, l *fakeLauncher, limit time.Duration) (*run, error) {
	r := newRun(l, "linux", "host", "app", t.TempDir())
	l.t, l.dir = t, r.dir
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	return r, r.smoke(ctx)
}

// The run passes when the app connects, starts its tray and quits with the
// host, and doctor prints a report, even one with a failing check.
func TestARunPassesWhenTheAppConnectsAndQuitsWithTheHost(t *testing.T) {
	if _, err := smokeWith(t, &fakeLauncher{doctor: report(t)}, 20*time.Second); err != nil {
		t.Fatal(err)
	}
}

// An app that never says it connected fails the run in time, and the dump
// has what it did say.
func TestAnAppThatNeverConnectsFailsWithItsOutput(t *testing.T) {
	r, err := smokeWith(t, &fakeLauncher{silent: true, doctor: report(t)}, 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), connectedLine) {
		t.Fatalf("err %v", err)
	}
	var dump strings.Builder
	r.dump(&dump)
	if !strings.Contains(dump.String(), "desktop app output") || !strings.Contains(dump.String(), startedLine) {
		t.Fatalf("dump:\n%s", dump.String())
	}
}

// Doctor output that is not a report, and an app that does not quit
// cleanly, each fail the run.
func TestABadReportOrAnUncleanQuitFails(t *testing.T) {
	if _, err := smokeWith(t, &fakeLauncher{doctor: "flockdeck: panic"}, 20*time.Second); err == nil || !strings.Contains(err.Error(), "no report") {
		t.Errorf("bad report: %v", err)
	}
	if _, err := smokeWith(t, &fakeLauncher{doctor: report(t), appExit: errors.New("exit status 2")}, 20*time.Second); err == nil || !strings.Contains(err.Error(), "desktop app did not quit cleanly") {
		t.Errorf("unclean quit: %v", err)
	}
}

// Each system finds its config directory under the run's own folder.
func TestEachSystemGetsAConfigDirectoryOfItsOwn(t *testing.T) {
	for goos, want := range map[string]string{
		"windows": "APPDATA=/b/config",
		"darwin":  "HOME=/b/home",
		"linux":   "XDG_CONFIG_HOME=/b/config",
	} {
		env, config := configEnv(goos, "/b")
		if !strings.Contains(filepath.ToSlash(strings.Join(env, " ")), want) || !strings.HasPrefix(filepath.ToSlash(config), "/b/") {
			t.Errorf("%s: %v, %s", goos, env, config)
		}
	}
}
