package mlxasm

import (
	"bytes"
	"context"
	"encoding/binary"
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

// The provider package finds the status and Forget of mlx-asm providers
// only through this.
var _ provider.Server = (*Providers)(nil)

// fakeProgram is testdata/fakemlxasm, built once per run into the test home.
var fakeProgram = sync.OnceValues(func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	exe := filepath.Join(home, "build", "mlx-asm")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, "./testdata/fakemlxasm").CombinedOutput(); err != nil {
		return "", fmt.Errorf("build fakemlxasm: %v\n%s", err, out)
	}
	// It is in the build folder of a checkout, as mlx-asm's own build puts it.
	shaders := filepath.Join(home, "src", "metal", "qwen4_spec.metal")
	if err := os.MkdirAll(filepath.Dir(shaders), 0o700); err != nil {
		return "", err
	}
	return exe, os.WriteFile(shaders, nil, 0o600)
})

// rig is a Runtime whose mlx-asm is the fake, on a machine of system goos,
// serving a Qwen4 model file.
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
	r.spec = Spec{ID: "local", ModelPath: r.gguf("Qwen4-35B-A3B-Q8_0.gguf", servedArch), Port: freePort(t)}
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

// gguf writes a GGUF file naming arch, after a few keys of other kinds as a
// model's writer puts them, and returns its path.
func (r *rig) gguf(name, arch string) string {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.WriteFile(path, ggufBytes(arch), 0o600); err != nil {
		r.t.Fatal(err)
	}
	return path
}

// ggufBytes is a GGUF v3 header: a uint32, a string array and, unless arch
// is "", general.architecture.
func ggufBytes(arch string) []byte {
	var b []byte
	u32 := func(v uint32) { b = binary.LittleEndian.AppendUint32(b, v) }
	u64 := func(v uint64) { b = binary.LittleEndian.AppendUint64(b, v) }
	str := func(v string) { u64(uint64(len(v))); b = append(b, v...) }
	b = append(b, "GGUF"...)
	u32(3)
	u64(0)
	keys := uint64(3)
	if arch == "" {
		keys = 2
	}
	u64(keys)
	str("general.alignment")
	u32(ggufUint32)
	u32(32)
	str("tokenizer.ggml.tokens")
	u32(ggufArray)
	u32(ggufString)
	u64(2)
	str("<s>")
	str("hello")
	if arch != "" {
		str("general.architecture")
		u32(ggufString)
		str(arch)
	}
	return b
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

// mlx-asm is started in its checkout on the model file, to serve on the
// loopback address only with the provider's settings, and answers where
// claude is sent.
func TestMLXASMServesTheModelOnLoopback(t *testing.T) {
	r := newRig(t, "darwin")
	r.spec.DraftPath = r.file("draft.gguf")
	r.spec.Q4 = true
	t.Setenv(q4Var, "0")
	base, err := r.prepare()
	if err != nil {
		t.Fatal(err)
	}
	args, env := r.recorded()
	want := []string{
		r.spec.ModelPath, "--serve", "--host", "127.0.0.1", "--port", strconv.Itoa(r.spec.Port),
		"--ctx", strconv.Itoa(provider.DefaultContextLength),
		"--draft", r.spec.DraftPath, "--draft-n", strconv.Itoa(provider.DefaultDraftCount),
	}
	if env[q4Var] != "1" {
		t.Errorf("MLXASM_ variables = %v, want 4-bit weights on", env)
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

// Turned off, 4-bit weights take out the machine's own MLXASM_TARGET_Q4.
func TestFourBitWeightsOffTakeOutTheMachinesSetting(t *testing.T) {
	base := []string{"PATH=/bin", q4Var + "=1"}
	if env := (Spec{}).env(base); !slices.Equal(env, []string{"PATH=/bin"}) {
		t.Errorf("env with 4-bit off = %q", env)
	}
	if env := (Spec{Q4: true}).env([]string{"PATH=/bin"}); !slices.Equal(env, []string{"PATH=/bin", q4Var + "=1"}) {
		t.Errorf("env with 4-bit on = %q", env)
	}
}

// With no path given and none on PATH, the status says where mlx-asm comes
// from.
func TestMLXASMNotFoundSaysHowToGetIt(t *testing.T) {
	r := newRig(t, "darwin")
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
	r := newRig(t, "darwin")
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
		r := newRig(t, "darwin")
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

// Other than on a Mac, where it serves, mlx-asm is refused with the reason,
// and never started.
func TestMLXASMIsRefusedOtherThanOnAMac(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		r := newRig(t, goos)
		if _, err := r.prepare(); err == nil {
			t.Fatalf("Prepare worked on %s", goos)
		}
		r.assertRefused("", "mlx-asm serves models only on a Mac. Use it on a Mac, or add a Local (Ollama) provider.")
		if _, err := os.Stat(r.record); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("mlx-asm was started on %s", goos)
		}
	}
}

// A program not in a checkout, with no Metal shaders beside it, is refused
// before it is started to fail opening them.
func TestAProgramWithoutItsShadersIsRefused(t *testing.T) {
	r := newRig(t, "darwin")
	if err := os.MkdirAll(filepath.Join(r.dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.spec.Program = r.file(filepath.Join("bin", "mlx-asm"))
	if _, err := r.prepare(); err == nil {
		t.Fatal("Prepare worked with no shaders")
	}
	r.assertRefused(CodeNotInstalled, "mlx-asm's Metal shaders are not at")
}

// A model mlx-asm does not serve is refused, naming what it is and what is
// needed: mlx-asm would run a prompt on it and exit.
func TestAModelMLXASMDoesNotServeIsRefused(t *testing.T) {
	r := newRig(t, "darwin")
	r.spec.ModelPath = r.gguf("Qwen3-0.6B-Q8_0.gguf", "qwen3")
	if _, err := r.prepare(); err == nil {
		t.Fatal("Prepare worked on a qwen3 model")
	}
	r.assertRefused("", "Qwen3-0.6B-Q8_0.gguf is a qwen3 model, and mlx-asm serves only Qwen4-35B-A3B (qwen4exp). Give the path of a Qwen4-35B-A3B .gguf file in Settings > Providers.")
	r.spec.ModelPath = r.file("not-a-model.gguf")
	if _, err := r.prepare(); err == nil {
		t.Fatal("Prepare worked on an empty file")
	}
	r.assertRefused("", "mlx-asm cannot read not-a-model.gguf: it is not a GGUF file")
	if _, err := os.Stat(r.record); !errors.Is(err, os.ErrNotExist) {
		t.Error("mlx-asm was started on a model it does not serve")
	}
}

// The architecture is read past keys of every kind before it, and a file
// cut short or naming none says so.
func TestTheArchitectureIsReadFromTheGGUFHeader(t *testing.T) {
	read := func(b []byte) (string, error) { return readArchitecture(bytes.NewReader(b)) }
	if arch, err := read(ggufBytes(servedArch)); err != nil || arch != servedArch {
		t.Errorf("architecture = %q, %v", arch, err)
	}
	if arch, err := read(ggufBytes("")); err != nil || arch != "" {
		t.Errorf("no architecture = %q, %v", arch, err)
	}
	whole := ggufBytes(servedArch)
	if _, err := read(whole[:len(whole)-3]); !errors.Is(err, errNotGGUF) {
		t.Errorf("a file cut short = %v", err)
	}
	if _, err := read([]byte("GGML0000")); !errors.Is(err, errNotGGUF) {
		t.Errorf("another format = %v", err)
	}
	huge := append([]byte("GGUF"), 3, 0, 0, 0)
	huge = binary.LittleEndian.AppendUint64(huge, 0)
	huge = binary.LittleEndian.AppendUint64(huge, 1)
	huge = binary.LittleEndian.AppendUint64(huge, 1<<62)
	if _, err := read(huge); !errors.Is(err, errNotGGUF) {
		t.Errorf("a key longer than any = %v", err)
	}
}

// mlx-asm that cannot load its model is refused with its last line.
func TestMLXASMThatStopsWhileLoadingIsRefusedWithItsLastLine(t *testing.T) {
	r := newRig(t, "darwin")
	t.Setenv("FAKE_MLXASM_EXIT", "mlx-asm serve: failed to initialize Qwen4 engine")
	if _, err := r.prepare(); err == nil {
		t.Fatal("Prepare worked when mlx-asm stopped")
	}
	r.assertRefused("", "mlx-asm stopped (exit status 1): mlx-asm serve: failed to initialize Qwen4 engine")
}

// A session start refused for something the user can fix says what fixes
// it, as provider.Refusal.
func TestAStartRefusalSaysWhatFixesIt(t *testing.T) {
	r := newRig(t, "darwin")
	r.path = ""
	a := &Providers{rt: r.rt}
	_, err := a.Prepare(context.Background(), provider.Provider{ID: r.spec.ID, ModelPath: r.spec.ModelPath, Port: r.spec.Port}, "")
	var refused *provider.Refusal
	if !errors.As(err, &refused) || refused.Fix != "Build it from github.com/lintware/mlx-asm and give its path in Settings > Providers" {
		t.Fatalf("Prepare = %v, want a refusal that says how to get mlx-asm", err)
	}
}
