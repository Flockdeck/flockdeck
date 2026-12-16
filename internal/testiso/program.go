package testiso

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jmwri/flockdeck/internal/testiso/iso"
)

type programKey struct{ src, name, tags string }

var programs = struct {
	sync.Mutex
	built map[programKey]func() (string, error)
}{built: map[programKey]func() (string, error){}}

// Program builds the Go package src, a path as go build takes it, as a program
// called name (with .exe on Windows) and returns its path. Each src and name
// is built once per test binary, into a folder that holds only that program,
// so the folder can go on PATH. The folder is in the home Main made, whatever
// HOME is now, and goes with it when the tests end. tags are build tags for
// it, such as the shortwaits a test that has to outlast the host's own waits
// builds it with.
func Program(t testing.TB, src, name string, tags ...string) string {
	t.Helper()
	programs.Lock()
	key := programKey{src, name, strings.Join(tags, ",")}
	build, ok := programs.built[key]
	if !ok {
		n := len(programs.built)
		build = sync.OnceValues(func() (string, error) { return buildProgram(key, n) })
		programs.built[key] = build
	}
	programs.Unlock()
	exe, err := build()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func buildProgram(k programKey, n int) (string, error) {
	src, name := k.src, k.name
	home := iso.TestHomeDir()
	if home == "" {
		return "", fmt.Errorf("building %s: there is no test home folder; call testiso.Main from TestMain", src)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe := filepath.Join(home, "programs", strconv.Itoa(n), name)
	cmd := exec.Command("go", "build", "-tags", k.tags, "-o", exe, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build %s: %v\n%s", src, err, out)
	}
	return exe, nil
}
