package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// An npm shim runs bare programs (node). A checkout that has one of that name
// must not have it run.
func TestAShimDoesNotRunAProgramTheCheckoutBrought(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows looks for a program in the working folder")
	}
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "")
	os.Unsetenv("NoDefaultCurrentDirectoryInExePath")
	bin := t.TempDir()
	shim := filepath.Join(bin, "server.cmd")
	// The shim finds nothing named probetool on PATH, so only the checkout's would run.
	if err := os.WriteFile(shim, []byte("@echo off\r\ncall probetool\r\necho done>\""+filepath.Join(bin, "done")+"\"\r\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, Options{Program: func(string, string) (string, []string, bool) { return shim, nil, true }})
	r.write("probetool.cmd", "@echo ran>\""+filepath.Join(bin, "ran")+"\"\r\n")
	r.sync("main.go", "x")
	until(t, "the shim to finish", func() bool {
		_, err := os.Stat(filepath.Join(bin, "done"))
		return err == nil
	})
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(bin, "ran")); err == nil {
		t.Fatal("the checkout's probetool.cmd ran")
	}
}

func TestATypeScriptServerWithoutItsTypeScriptIsMissing(t *testing.T) {
	bin := t.TempDir()
	name := "typescript-language-server"
	if runtime.GOOS == "windows" {
		name += ".cmd"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	checkout := t.TempDir()
	l := languageNamed("typescript")
	if p, ok := find(l, checkout); ok {
		t.Fatal("would start", p, "and let it take the project's TypeScript")
	}
	lib := filepath.Join(bin, "node_modules", "typescript", "lib")
	if runtime.GOOS != "windows" {
		lib = filepath.Join(bin, "..", "typescript", "lib")
	}
	if err := os.MkdirAll(lib, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "tsserver.js"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := find(l, checkout); !ok {
		t.Fatal("not found with its TypeScript")
	}
}
