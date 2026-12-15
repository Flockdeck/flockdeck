package ollama

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

const gb = 1 << 30

// fakeProgram is testdata/fakeollama, built once per run into the test home.
var fakeProgram = sync.OnceValues(func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	exe := filepath.Join(home, "fakeollama", "ollama")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, "./testdata/fakeollama").CombinedOutput(); err != nil {
		return "", fmt.Errorf("build fakeollama: %v\n%s", err, out)
	}
	return exe, nil
})

// fakeConfig is what testdata/fakeollama reads.
type fakeConfig struct {
	Models    []string `json:"models"`
	Size      uint64   `json:"size"`
	VRAM      uint64   `json:"vram"`
	Exit      string   `json:"exit"`
	PullError string   `json:"pullError"`
	Log       string   `json:"log"`
	Env       string   `json:"env"`
	Starts    string   `json:"starts"`
	Says      []string `json:"says"`
	PullTotal int64    `json:"pullTotal"`
	PullHold  bool     `json:"pullHold"`
	PullCrash bool     `json:"pullCrash"`
	PullCut   bool     `json:"pullCut"`
}

// rig is a Runtime whose ollama is the fake, with a test clock for the idle
// stop, a fake memory reading and a fake Ollama app server.
type rig struct {
	t   *testing.T
	cfg fakeConfig
	// opts made rt, without its Changed.
	opts   Options
	rt     *Runtime
	spec   Spec
	timers *timers
	memory *memory
	tray   *tray
	// disk is the space the disk that holds the models has free.
	disk uint64
	// notes is where an adapter on the rig notes its downloads.
	notes string

	mu      sync.Mutex
	changes []State
}

const model = "qwen:test"

// newRig builds a rig; change adjusts the fake's config before it is written.
func newRig(t *testing.T, change func(*fakeConfig)) *rig {
	t.Helper()
	program, err := fakeProgram()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r := &rig{
		t: t,
		cfg: fakeConfig{
			Models: []string{model},
			Size:   18 * gb,
			VRAM:   18 * gb,
			Log:    filepath.Join(dir, "requests.log"),
			Env:    filepath.Join(dir, "env.json"),
			Starts: dir,
		},
		spec:   Spec{ID: "local", Model: model, Port: freePort(t)},
		notes:  filepath.Join(dir, "downloads"),
		timers: &timers{},
		memory: &memory{free: 20 * gb},
		disk:   1000 * gb,
		tray:   newTray(t),
	}
	if change != nil {
		change(&r.cfg)
	}
	b, err := json.Marshal(r.cfg)
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config.json")
	if err := os.WriteFile(config, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLOCKDECK_FAKE_OLLAMA", "1")
	t.Setenv("FAKE_OLLAMA_CONFIG", config)
	r.opts = Options{
		Program:      func() (string, error) { return program, nil },
		Memory:       r.memory,
		TrayURL:      r.tray.srv.URL,
		AfterFunc:    r.timers.after,
		StartTimeout: 30 * time.Second,
		DiskFree:     func(string) (uint64, error) { return r.disk, nil },
		ModelsDir:    filepath.Join(dir, "models"),
	}
	opts := r.opts
	opts.Changed = func(_ string, s Status) {
		r.mu.Lock()
		r.changes = append(r.changes, s.State)
		r.mu.Unlock()
	}
	r.rt = New(opts)
	t.Cleanup(r.rt.Close)
	return r
}

func (r *rig) prepare() (string, error) {
	return r.rt.Prepare(context.Background(), r.spec)
}

func (r *rig) mustPrepare() string {
	r.t.Helper()
	url, err := r.prepare()
	if err != nil {
		r.t.Fatalf("Prepare: %v", err)
	}
	return url
}

// answering reports whether the provider's server answers on its port.
func (r *rig) answering() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return api{base: r.spec.withDefaults().baseURL(), client: http.DefaultClient}.version(ctx) == nil
}

// starts is how many times the fake was started.
func (r *rig) starts() int {
	r.t.Helper()
	names, err := filepath.Glob(filepath.Join(r.cfg.Starts, "start-*"))
	if err != nil {
		r.t.Fatal(err)
	}
	return len(names)
}

// requests is the fake's request log.
func (r *rig) requests() string {
	b, err := os.ReadFile(r.cfg.Log)
	if err != nil && !os.IsNotExist(err) {
		r.t.Fatal(err)
	}
	return string(b)
}

// serverEnv is the OLLAMA_ variables the fake was started with.
func (r *rig) serverEnv() map[string]string {
	r.t.Helper()
	b, err := os.ReadFile(r.cfg.Env)
	if err != nil {
		r.t.Fatal(err)
	}
	env := map[string]string{}
	if err := json.Unmarshal(b, &env); err != nil {
		r.t.Fatal(err)
	}
	return env
}

func (r *rig) stateChanges() []State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]State(nil), r.changes...)
}

// assertRefused checks the status is Refused with a reason containing want,
// and that the server is not left running.
func (r *rig) assertRefused(want string) {
	r.t.Helper()
	st := r.rt.Status(r.spec.ID)
	if st.State != Refused || !strings.Contains(st.Reason, want) {
		r.t.Errorf("status = %+v, want refused with %q", st, want)
	}
	if r.answering() {
		r.t.Error("the server was left running after the refusal")
	}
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
	d       time.Duration
	f       func()
	mu      sync.Mutex
	stopped bool
}

func (ts *timers) after(d time.Duration, f func()) Timer {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t := &timer{d: d, f: f}
	ts.pending = append(ts.pending, t)
	return t
}

func (ts *timers) count() int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return len(ts.pending)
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

// fire runs the call as though the time had passed, stopped or not: a real
// timer can fire just as it is stopped.
func (t *timer) fire() { t.f() }

type memory struct {
	free uint64
	err  error
}

func (m *memory) Free() (uint64, error) { return m.free, m.err }

// tray fakes the Ollama app's server on 11434: only /api/ps.
type tray struct {
	srv    *httptest.Server
	mu     sync.Mutex
	loaded []string
}

func newTray(t *testing.T) *tray {
	tr := &tray{}
	tr.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ps" {
			http.NotFound(w, r)
			return
		}
		tr.mu.Lock()
		defer tr.mu.Unlock()
		models := []map[string]any{}
		for _, m := range tr.loaded {
			models = append(models, map[string]any{"name": m, "size": 1, "size_vram": 1})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
	}))
	t.Cleanup(tr.srv.Close)
	return tr
}

func (tr *tray) load(names ...string) {
	tr.mu.Lock()
	tr.loaded = names
	tr.mu.Unlock()
}
