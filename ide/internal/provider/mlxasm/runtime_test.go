package mlxasm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/provider/localserver"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// fakeProgram is testdata/fakemlxasm, built once per run into the test home.
var fakeProgram = sync.OnceValues(func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	exe := filepath.Join(home, "fakemlxasm", "mlx-asm")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, "./testdata/fakemlxasm").CombinedOutput(); err != nil {
		return "", fmt.Errorf("build fakemlxasm: %v\n%s", err, out)
	}
	return exe, nil
})

// rig is a Runtime whose mlx-asm is the fake, on a machine of system goos.
type rig struct {
	t      *testing.T
	rt     *Runtime
	spec   Spec
	dir    string
	record string
	// path is what PATH finds mlx-asm at, "" for nothing.
	path string
}

func newRig(t *testing.T, goos string) *rig {
	t.Helper()
	fake, err := fakeProgram()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r := &rig{t: t, dir: dir, record: filepath.Join(dir, "record.json"), path: fake}
	r.spec = Spec{ID: "local", ModelPath: r.file("Qwen4-35B-A3B-Q8_0.gguf"), Port: freePort(t)}
	t.Setenv("FLOCKDECK_FAKE_MLXASM", "1")
	t.Setenv("FAKE_MLXASM_STARTS", dir)
	t.Setenv("FAKE_MLXASM_RECORD", r.record)
	r.rt = New(Options{
		GOOS: goos,
		LookPath: func(name string) (string, error) {
			if name != program || r.path == "" {
				return "", exec.ErrNotFound
			}
			return r.path, nil
		},
		AfterFunc:    func(time.Duration, func()) localserver.Timer { return stopped{} },
		StartTimeout: 30 * time.Second,
	})
	t.Cleanup(r.rt.Close)
	return r
}

// file makes an empty file in the rig's folder and returns its path.
func (r *rig) file(name string) string {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		r.t.Fatal(err)
	}
	return path
}

func (r *rig) prepare() (string, error) { return r.rt.Prepare(context.Background(), r.spec) }

// recorded is the arguments and MLXASM_ variables the fake was started with.
func (r *rig) recorded() (args []string, env map[string]string) {
	r.t.Helper()
	b, err := os.ReadFile(r.record)
	if err != nil {
		r.t.Fatal(err)
	}
	var got struct {
		Args []string          `json:"args"`
		Env  map[string]string `json:"env"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		r.t.Fatal(err)
	}
	return got.Args, got.Env
}

// assertRefused checks the status is refused with code, with a reason that
// has want in it.
func (r *rig) assertRefused(code localserver.Code, want string) {
	r.t.Helper()
	st := r.rt.Status(r.spec.ID)
	if st.State != localserver.Refused || st.Code != code || !strings.Contains(st.Reason, want) {
		r.t.Errorf("status = %+v, want refused with %q and %q", st, code, want)
	}
}

type stopped struct{}

func (stopped) Stop() bool { return true }

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// mlx-asm is started on the model file to serve on the loopback address
// only, with the provider's settings, and answers where claude is sent.
func TestMLXASMServesTheModelOnLoopback(t *testing.T) {
	r := newRig(t, "linux")
	r.spec.DraftPath = r.file("draft.gguf")
	r.spec.Threads = 8
	base, err := r.prepare()
	if err != nil {
		t.Fatal(err)
	}
	args, _ := r.recorded()
	want := []string{
		r.spec.ModelPath, "--serve", "--host", "127.0.0.1", "--port", strconv.Itoa(r.spec.Port),
		"--ctx", strconv.Itoa(provider.DefaultContextLength), "--backend", "asm",
		"--draft", r.spec.DraftPath, "--draft-n", strconv.Itoa(provider.DefaultDraftCount), "--threads", "8",
	}
	if !slices.Equal(args, want) {
		t.Errorf("args = %q\nwant %q", args, want)
	}
	resp, err := http.Get(base + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /v1/models at %s: %s", base, resp.Status)
	}
	if st := r.rt.Status(r.spec.ID); st.State != localserver.Ready {
		t.Errorf("status = %+v, want ready", st)
	}
}

// On a Mac, auto is the metal backend and the 4-bit switch sets
// MLXASM_TARGET_Q4; turned off, the machine's own setting is taken out.
func TestTheBackendAndFourBitWeightsFollowTheMachine(t *testing.T) {
	on := Spec{ModelPath: "/m.gguf", Port: 1, ContextLength: 2048, Backend: "auto", Q4: true}
	if got := on.backend("darwin"); got != "metal" {
		t.Errorf("auto on a Mac = %q, want metal", got)
	}
	if got := on.backend("linux"); got != "asm" {
		t.Errorf("auto on Linux = %q, want asm", got)
	}
	base := []string{"PATH=/bin", q4Var + "=1"}
	if env := on.env(base, "darwin"); !slices.Equal(env, []string{"PATH=/bin", q4Var + "=1"}) {
		t.Errorf("env with 4-bit on a Mac = %q", env)
	}
	off := on
	off.Q4 = false
	if env := off.env(base, "darwin"); !slices.Equal(env, []string{"PATH=/bin"}) {
		t.Errorf("env with 4-bit off = %q, want the machine's MLXASM_TARGET_Q4 taken out", env)
	}
	if env := on.env(base, "linux"); !slices.Equal(env, []string{"PATH=/bin"}) {
		t.Errorf("env with 4-bit on Linux = %q, want none", env)
	}
}

// With no path given and none on PATH, the status says where mlx-asm comes
// from.
func TestMLXASMNotFoundSaysHowToGetIt(t *testing.T) {
	r := newRig(t, "linux")
	r.path = ""
	if _, err := r.prepare(); err == nil {
		t.Fatal("Prepare worked with no mlx-asm")
	}
	r.assertRefused(CodeNotInstalled, "mlx-asm is not installed on this machine. Build it from github.com/lintware/mlx-asm and give its path in Settings > Providers.")
}

// A program path given that has nothing there is named, with the home
// folder taken out.
func TestAGivenProgramPathWithNothingThereIsRefused(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, "linux")
	r.spec.Program = filepath.Join(home, "src", "mlx-asm", "build", "mlx-asm")
	if _, err := r.prepare(); err == nil {
		t.Fatal("Prepare worked with no program at the path")
	}
	r.assertRefused(CodeNotInstalled, "There is no mlx-asm program at "+filepath.Join("~", "src", "mlx-asm", "build", "mlx-asm"))
	if st := r.rt.Status(r.spec.ID); strings.Contains(st.Reason, home) {
		t.Errorf("the reason shows the home folder: %q", st.Reason)
	}
}

// A model or draft file that is not there is refused before mlx-asm is
// started, which would load nothing.
func TestAMissingModelFileIsRefusedBeforeStarting(t *testing.T) {
	for _, draft := range []bool{false, true} {
		r := newRig(t, "linux")
		missing := filepath.Join(r.dir, "gone.gguf")
		what := "model"
		if draft {
			r.spec.DraftPath, what = missing, "draft model"
		} else {
			r.spec.ModelPath = missing
		}
		if _, err := r.prepare(); err == nil {
			t.Fatalf("Prepare worked with no %s file", what)
		}
		r.assertRefused(CodeModelMissing, "There is no "+what+" file at")
		if _, err := os.Stat(r.record); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("mlx-asm was started with no %s file", what)
		}
	}
}

// On Windows mlx-asm is refused with the reason, and never started.
func TestMLXASMIsRefusedOnWindows(t *testing.T) {
	r := newRig(t, "windows")
	if _, err := r.prepare(); err == nil {
		t.Fatal("Prepare worked on Windows")
	}
	r.assertRefused("", "mlx-asm does not run on Windows")
	if _, err := os.Stat(r.record); !errors.Is(err, os.ErrNotExist) {
		t.Error("mlx-asm was started on Windows")
	}
}

// mlx-asm that cannot load its model is refused with its last line.
func TestMLXASMThatStopsWhileLoadingIsRefusedWithItsLastLine(t *testing.T) {
	r := newRig(t, "linux")
	t.Setenv("FAKE_MLXASM_EXIT", "mlx-asm serve: failed to initialize Qwen4 engine")
	if _, err := r.prepare(); err == nil {
		t.Fatal("Prepare worked when mlx-asm stopped")
	}
	r.assertRefused("", "mlx-asm stopped (exit status 1): mlx-asm serve: failed to initialize Qwen4 engine")
}

// A session start refused for something the user can fix says what fixes
// it, as provider.Refusal.
func TestAStartRefusalSaysWhatFixesIt(t *testing.T) {
	r := newRig(t, "linux")
	r.path = ""
	a := &Providers{rt: r.rt}
	_, err := a.Prepare(context.Background(), provider.Provider{ID: r.spec.ID, ModelPath: r.spec.ModelPath, Port: r.spec.Port}, "")
	var refused *provider.Refusal
	if !errors.As(err, &refused) || refused.Fix != "Build it from github.com/lintware/mlx-asm and give its path in Settings > Providers" {
		t.Fatalf("Prepare = %v, want a refusal that says how to get mlx-asm", err)
	}
}
