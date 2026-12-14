package testiso

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"

	"github.com/jmwri/flockdeck/internal/testiso/iso"
)

type programKey struct{ src, name string }

var programs = struct {
	sync.Mutex
	built map[programKey]func() (string, error)
}{built: map[programKey]func() (string, error){}}

// Program builds the Go package src, a path as go build takes it, as a program
// called name (with .exe on Windows) and returns its path. Each src and name
// is built once per test binary, into a folder that holds only that program,
// so the folder can go on PATH. The folder is in the home Main made, whatever
// HOME is now, and goes with it when the tests end.
func Program(t testing.TB, src, name string) string {
	t.Helper()
	programs.Lock()
	build, ok := programs.built[programKey{src, name}]
	if !ok {
		n := len(programs.built)
		build = sync.OnceValues(func() (string, error) { return buildProgram(src, name, n) })
		programs.built[programKey{src, name}] = build
	}
	programs.Unlock()
	exe, err := build()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func buildProgram(src, name string, n int) (string, error) {
	home := iso.TestHomeDir()
	if home == "" {
		return "", fmt.Errorf("building %s: there is no test home folder; call testiso.Main from TestMain", src)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe := filepath.Join(home, "programs", strconv.Itoa(n), name)
	cmd := exec.Command("go", "build", "-o", exe, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build %s: %v\n%s", src, err, out)
	}
	return exe, nil
}
