//go:build !js

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// wasmBudget is the most secure.wasm may weigh, built as the remote build
// builds it. A phone downloads all of it before the remote client can show
// anything: 9.35 MB, 1.82 MB with Brotli, is nine tenths of a first visit.
// Raise it only for something the channel needs.
const wasmBudget = 10_000_000

// heavy are packages the channel does not need that would add to it. proto
// is there because what it sets up is linked in, so each change to the API
// would change the module and send every phone all of it again; the channel
// takes what it shares with the API from proto/wire.
var heavy = []string{"net/http", "text/template", "html/template", "regexp", "compress/flate", "github.com/jmwri/flockdeck/ide/proto"}

func TestTheChannelModuleKeepsToItsBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the module")
	}
	env := append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	deps, err := goCmd(env, "list", "-deps", ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range strings.Fields(deps) {
		for _, h := range heavy {
			if p == h {
				t.Errorf("the channel module imports %s", p)
			}
		}
	}
	out := filepath.Join(t.TempDir(), "secure.wasm")
	// As scripts/remote.mjs builds it.
	if msg, err := goCmd(env, "build", "-p", "1", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w -buildid=", "-o", out, "."); err != nil {
		t.Fatal(msg)
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > wasmBudget {
		t.Errorf("secure.wasm is %d bytes, over its budget of %d", fi.Size(), wasmBudget)
	}
}

func goCmd(env []string, args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Env = env
	b, err := cmd.CombinedOutput()
	return string(b), err
}
