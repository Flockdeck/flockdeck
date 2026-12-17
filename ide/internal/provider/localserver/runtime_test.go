package localserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// fakeProgram is testdata/fakeserver, built once per run into the test home.
var fakeProgram = sync.OnceValues(func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	exe := filepath.Join(home, "fakeserver", "server")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, "./testdata/fakeserver").CombinedOutput(); err != nil {
		return "", fmt.Errorf("build fakeserver: %v\n%s", err, out)
	}
	return exe, nil
})

// spec is a provider of the test kind. Flag stands for a setting that needs
// a server of its own.
type spec struct {
	id   string
	port int
	flag string
}

func (s spec) Key() string            { return s.id }
func (s spec) Filled() spec           { return s }
func (s spec) ListenPort() int        { return s.port }
func (s spec) Idle() time.Duration    { return time.Minute }
func (s spec) SameServer(o spec) bool { return s == o }
func (s spec) Check() error {
	if s.id == "" {
		return errors.New("no id")
	}
	return nil
}

// kind runs the fake. ready, when set, readies a started server.
type kind struct {
	program string
	ready   func(ctx context.Context, base string) (Status, error)
}

func (kind) Name() string                { return "Fake" }
func (k kind) Find(spec) (string, error) { return k.program, nil }
func (kind) Command(_ string, s spec) Command {
	return Command{Args: []string{strconv.Itoa(s.port)}}
}

func (kind) Probe(ctx context.Context, base string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/ping", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ping: %s", resp.Status)
	}
	return nil
}

func (k kind) Ready(ctx context.Context, base string, _ spec, _ *Process, say func(Status)) (Status, error) {
	if k.ready == nil {
		return Status{}, nil
	}
	say(Status{State: Loading})
	return k.ready(ctx, base)
}

func (kind) Busy(was, want spec) error {
	return fmt.Errorf("busy with %q, not %q", was.flag, want.flag)
}

func (kind) Explain(err error) (string, Code) { return err.Error(), "" }

// rig is a Runtime of the test kind, with a test clock for the idle stop.
type rig struct {
	t      *testing.T
	rt     *Runtime[spec]
	spec   spec
	starts string
	timers *timers
}

func newRig(t *testing.T, k func(*kind)) *rig {
	t.Helper()
	program, err := fakeProgram()
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, spec: spec{id: "local", port: freePort(t)}, starts: t.TempDir(), timers: &timers{}}
	t.Setenv("FLOCKDECK_FAKE_SERVER", "1")
	t.Setenv("FAKE_SERVER_STARTS", r.starts)
	made := kind{program: program}
	if k != nil {
		k(&made)
	}
	r.rt = New[spec](made, Options{AfterFunc: r.timers.after, StartTimeout: 30 * time.Second})
	t.Cleanup(r.rt.Close)
	return r
}

func (r *rig) prepare() (string, error) { return r.rt.Prepare(context.Background(), r.spec) }

func (r *rig) mustPrepare() string {
	r.t.Helper()
	url, err := r.prepare()
	if err != nil {
		r.t.Fatalf("Prepare: %v", err)
	}
	return url
}

// startCount is how many times the fake was started.
func (r *rig) startCount() int {
	r.t.Helper()
	names, err := filepath.Glob(filepath.Join(r.starts, "start-*"))
	if err != nil {
		r.t.Fatal(err)
	}
	return len(names)
}

func (r *rig) answering() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return kind{}.Probe(ctx, BaseURL(r.spec.port)) == nil
}

// until waits for the status to satisfy ok.
func (r *rig) until(what string, ok func(Status) bool) Status {
	r.t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if st := r.rt.Status(r.spec.id); ok(st) {
			return st
		}
	}
	r.t.Fatalf("%s: status %+v", what, r.rt.Status(r.spec.id))
	return Status{}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// timers is a test clock for the idle stop: nothing fires until the test
// fires it.
type timers struct {
	mu      sync.Mutex
	pending []*timer
}

type timer struct {
	f       func()
	mu      sync.Mutex
	stopped bool
}

func (ts *timers) after(_ time.Duration, f func()) Timer {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t := &timer{f: f}
	ts.pending = append(ts.pending, t)
	return t
}

func (ts *timers) last(t *testing.T) *timer {
	t.Helper()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if len(ts.pending) == 0 {
		t.Fatal("no idle stop was scheduled")
	}
	return ts.pending[len(ts.pending)-1]
}

func (t *timer) Stop() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}

func (t *timer) isStopped() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stopped
}

// Sessions share one server, which outlives the last of them by the idle
// timeout and is then stopped.
func TestSessionsShareAServerThatStopsWhenIdle(t *testing.T) {
	r := newRig(t, nil)
	if url := r.mustPrepare(); url != BaseURL(r.spec.port) {
		t.Errorf("Prepare = %q, want %q", url, BaseURL(r.spec.port))
	}
	r.mustPrepare()
	if n := r.startCount(); n != 1 {
		t.Fatalf("two sessions started the server %d times", n)
	}
	if st := r.rt.Status(r.spec.id); st.State != Ready {
		t.Fatalf("status = %+v, want ready", st)
	}
	r.rt.Release(r.spec)
	r.timers.mu.Lock()
	early := len(r.timers.pending)
	r.timers.mu.Unlock()
	if early != 0 {
		t.Fatal("an idle stop was scheduled while a session still used the server")
	}
	r.rt.Release(r.spec)
	r.timers.last(t).f()
	if r.answering() {
		t.Error("the server still answers after the idle stop")
	}
	if st := r.rt.Status(r.spec.id); st.State != Stopped {
		t.Errorf("status = %+v, want stopped", st)
	}
}

// A session that starts before the idle stop fires keeps the server, and a
// stale stop firing afterwards does nothing.
func TestASessionBeforeTheIdleStopKeepsTheServer(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	r.rt.Release(r.spec)
	stale := r.timers.last(t)
	r.mustPrepare()
	if !stale.isStopped() {
		t.Error("the idle stop was not cancelled by the new session")
	}
	stale.f()
	if !r.answering() || r.startCount() != 1 {
		t.Errorf("answering %v after %d starts, want the first server kept", r.answering(), r.startCount())
	}
}

// A server that exits while starting is refused with its last line, with
// the home folder taken out of it.
func TestAServerThatExitsWhileStartingIsRefusedWithItsLastLine(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, nil)
	t.Setenv("FAKE_SERVER_EXIT", "cannot open "+filepath.Join(home, "models", "m.gguf"))
	_, err = r.prepare()
	if err == nil || !strings.Contains(err.Error(), "cannot open ~") || strings.Contains(err.Error(), home) {
		t.Fatalf("Prepare = %v, want the last line with ~ for the home folder", err)
	}
	if st := r.rt.Status(r.spec.id); st.State != Refused || !strings.Contains(st.Reason, "Fake stopped") {
		t.Errorf("status = %+v, want refused naming the server", st)
	}
}

// Something else on the provider's port is found before a server is
// started to fail there.
func TestAPortHeldByAnotherProgramIsRefused(t *testing.T) {
	r := newRig(t, nil)
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	r.spec.port = other.Listener.Addr().(*net.TCPAddr).Port
	if _, err := r.prepare(); err == nil || !strings.Contains(err.Error(), "already in use by another program") {
		t.Fatalf("Prepare = %v, want the port refusal", err)
	}
	if n := r.startCount(); n != 0 {
		t.Errorf("the server was started %d times over another program", n)
	}
}

// A server of the kind already on the port, such as one a Flockdeck that was
// killed left running, is named as that, not as some other program.
func TestAPortHeldByALeftoverServerSaysSo(t *testing.T) {
	r := newRig(t, nil)
	left := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer left.Close()
	r.spec.port = left.Listener.Addr().(*net.TCPAddr).Port
	if _, err := r.prepare(); err == nil || !strings.Contains(err.Error(), "Fake is already answering on port") {
		t.Fatalf("Prepare = %v, want the leftover server named", err)
	}
	if n := r.startCount(); n != 0 {
		t.Errorf("the server was started %d times over the leftover one", n)
	}
}

// Two providers cannot share a port.
func TestTwoProvidersCannotShareAPort(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	other := spec{id: "other", port: r.spec.port}
	if _, err := r.rt.Prepare(context.Background(), other); err == nil || !strings.Contains(err.Error(), "in use by the Fake provider local") {
		t.Fatalf("Prepare = %v, want the shared port refused", err)
	}
}

// A server its sessions use is not restarted for other settings: the kind
// says why.
func TestAServerInUseIsNotRestartedForOtherSettings(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	changed := r.spec
	changed.flag = "new"
	if _, err := r.rt.Prepare(context.Background(), changed); err == nil || err.Error() != `busy with "", not "new"` {
		t.Fatalf("Prepare = %v, want the kind's busy refusal", err)
	}
	if !r.answering() || r.startCount() != 1 {
		t.Error("the server its session uses was not left running")
	}
}

// The kind readies a started server, and a failure there refuses the
// provider and stops the server.
func TestAServerTheKindCannotReadyIsStopped(t *testing.T) {
	r := newRig(t, func(k *kind) {
		k.ready = func(context.Context, string) (Status, error) { return Status{}, errors.New("no model") }
	})
	if _, err := r.prepare(); err == nil || err.Error() != "no model" {
		t.Fatalf("Prepare = %v, want the kind's error", err)
	}
	if st := r.rt.Status(r.spec.id); st.State != Refused || st.Reason != "no model" {
		t.Errorf("status = %+v, want refused with the kind's reason", st)
	}
	if r.answering() {
		t.Error("the server was left running after the refusal")
	}
}

// A server that stops under its sessions is started again for them, but
// not over and over.
func TestAServerThatStopsUnderItsSessionsStartsAgainOnce(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	kill := func() {
		if err := r.rt.Running(r.spec.id).Kill(); err != nil {
			t.Fatal(err)
		}
	}
	kill()
	r.until("started again", func(st Status) bool { return st.State == Ready && r.startCount() == 2 })
	if !r.answering() {
		t.Fatal("the server started again does not answer")
	}
	kill()
	st := r.until("refused", func(st Status) bool { return st.State == Refused })
	if !strings.Contains(st.Reason, "Fake stopped by itself") || !strings.Contains(st.Reason, "again within a minute") || r.startCount() != 2 {
		t.Fatalf("status %+v after %d starts", st, r.startCount())
	}
}

// Pinned work holds the server up: sessions and other pinned work are
// refused meanwhile, and the idle stop is scheduled once it ends.
func TestPinnedWorkHoldsTheServer(t *testing.T) {
	r := newRig(t, nil)
	err := r.rt.Pinned(context.Background(), r.spec, Status{State: Downloading}, func(ctx context.Context, w Work) error {
		if !w.Process.Running() || w.Base != BaseURL(r.spec.port) {
			t.Errorf("work got process running %v at %q", w.Process.Running(), w.Base)
		}
		if st := w.Status(); st.State != Downloading {
			t.Errorf("status during the work = %+v, want downloading", st)
		}
		if _, err := r.prepare(); !errors.Is(err, ErrPinned) {
			t.Errorf("Prepare during the work = %v, want ErrPinned", err)
		}
		if err := r.rt.Pinned(ctx, r.spec, Status{}, func(context.Context, Work) error { return nil }); !errors.Is(err, ErrPinned) {
			t.Errorf("second Pinned = %v, want ErrPinned", err)
		}
		w.Set(Status{State: Stopped})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r.timers.last(t).f()
	if r.answering() {
		t.Error("the server still answers after the idle stop that followed the work")
	}
}

// Close stops the servers, and nothing starts after it.
func TestCloseStopsServersAndRefusesStarts(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	r.rt.Close()
	if r.answering() {
		t.Error("the server still answers after Close")
	}
	if _, err := r.prepare(); !errors.Is(err, ErrShuttingDown) {
		t.Errorf("Prepare after Close = %v, want ErrShuttingDown", err)
	}
}

// A start waiting for the start lock gives up when its context ends.
func TestAStartWaitingForTheLockGivesUp(t *testing.T) {
	r := newRig(t, nil)
	release, err := r.rt.Hold(context.Background(), r.spec)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.rt.Prepare(ctx, r.spec); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Prepare = %v, want it to give up", err)
	}
}

func TestRedactTakesOutTheHomeFolderAndControlCharacters(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	got := Redact("open " + filepath.Join(home, "a.gguf") + "\x1b[31m failed\r")
	if want := "open " + filepath.Join("~", "a.gguf") + "[31m failed"; got != want {
		t.Errorf("Redact = %q, want %q", got, want)
	}
	if got := Redact(strings.Repeat("x", maxShown+10)); len([]rune(got)) != maxShown+3 {
		t.Errorf("a long line is %d runes, want it clipped to %d and ...", len([]rune(got)), maxShown)
	}
}

// The idle stop runs on a timer's own goroutine, where a panic would end
// the host with every session: it is recovered there.
func TestAPanicInTheIdleStopIsRecovered(t *testing.T) {
	r := newRig(t, nil)
	var armed atomic.Bool
	r.rt.opts.Changed = func(_ string, st Status) {
		if armed.Load() && st.State == Stopped {
			panic("changed")
		}
	}
	r.mustPrepare()
	r.rt.Release(r.spec)
	armed.Store(true)
	r.timers.last(t).f()
	if r.answering() {
		t.Error("the server still answers after the idle stop")
	}
	// The start lock was given back as the panic unwound.
	armed.Store(false)
	r.mustPrepare()
}

// kept is how many providers the runtime holds a server for.
func (r *rig) kept() int {
	r.rt.mu.Lock()
	defer r.rt.mu.Unlock()
	return len(r.rt.servers)
}

// A removed provider's server runs on for the sessions using it, then stops
// and is let go of at once, without the idle timeout. One stopped already is
// let go of as it is removed.
func TestARemovedProviderIsLetGoOnceItsSessionsEnd(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	r.rt.Release(r.spec)
	r.timers.last(t).f()
	r.rt.Forget(r.spec.id)
	r.timers.last(t).f()
	if n := r.kept(); n != 0 {
		t.Fatalf("a stopped provider removed: %d servers kept", n)
	}

	r.mustPrepare()
	r.rt.Forget(r.spec.id)
	if !r.answering() || r.kept() != 1 {
		t.Fatalf("removed under a session: answering %v, %d servers kept", r.answering(), r.kept())
	}
	r.rt.Release(r.spec)
	r.timers.last(t).f()
	if r.answering() || r.kept() != 0 {
		t.Errorf("its last session ended: answering %v, %d servers kept", r.answering(), r.kept())
	}
}
