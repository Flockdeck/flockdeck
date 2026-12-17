// Command fakemlxasm stands in for `mlx-asm <model> --serve` in the mlxasm
// package's tests. It takes mlx-asm's serving arguments, records them and
// its MLXASM_ variables in the file FAKE_MLXASM_RECORD, and answers
// GET /v1/models as mlx-asm does, on the host and port it was given, once it
// finds src/metal/qwen4_spec.metal in its working folder. With
// FAKE_MLXASM_EXIT set it prints that and exits instead, as mlx-asm does
// when it cannot load its model.
//
// It never starts a process, and it refuses to run unless the test that built
// it asked for it (FLOCKDECK_FAKE_MLXASM=1) and fewer than maxStarts copies
// have started in the folder FAKE_MLXASM_STARTS.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const maxStarts = 50

func main() {
	if os.Getenv("FLOCKDECK_FAKE_MLXASM") != "1" {
		fmt.Fprintln(os.Stderr, "fakemlxasm: not started by its test")
		os.Exit(3)
	}
	if !countStart(os.Getenv("FAKE_MLXASM_STARTS")) {
		fmt.Fprintln(os.Stderr, "fakemlxasm: started too many times")
		os.Exit(4)
	}
	args := os.Args[1:]
	record(args)
	if last := os.Getenv("FAKE_MLXASM_EXIT"); last != "" {
		fmt.Fprintln(os.Stderr, last)
		os.Exit(1)
	}
	// As mlx-asm does, it opens its shaders from its working folder.
	if _, err := os.Stat(filepath.Join("src", "metal", "qwen4_spec.metal")); err != nil {
		fmt.Fprintln(os.Stderr, "failed to open src/metal/qwen4_spec.metal")
		os.Exit(1)
	}
	host, port := flag(args, "--host"), flag(args, "--port")
	if len(args) == 0 || !contains(args, "--serve") || port == "" {
		fmt.Fprintln(os.Stderr, "fakemlxasm: only serving is faked")
		os.Exit(2)
	}
	if host == "" {
		// As mlx-asm does: every address when none is given.
		host = "0.0.0.0"
	}
	http.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"qwen4-35b-a3b","object":"model","owned_by":"mlx-asm"}]}`))
	})
	l, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		fmt.Fprintln(os.Stderr, "bind:", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "mlx-asm Production Server READY")
	if err := http.Serve(l, nil); err != nil {
		os.Exit(1)
	}
}

func flag(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func contains(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

// record writes the arguments and the MLXASM_ variables for the test.
func record(args []string) {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if name, value, _ := strings.Cut(kv, "="); strings.HasPrefix(strings.ToUpper(name), "MLXASM_") {
			env[name] = value
		}
	}
	b, _ := json.Marshal(map[string]any{"args": args, "env": env})
	_ = os.WriteFile(os.Getenv("FAKE_MLXASM_RECORD"), b, 0o600)
}

// countStart claims the next free start file in dir, and reports false once
// maxStarts are taken.
func countStart(dir string) bool {
	for i := 0; i < maxStarts; i++ {
		f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("start-%d", i)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return true
		}
	}
	return false
}
