package term

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBatchFileArgumentsCannotRunCommands(t *testing.T) {
	bat := filepath.Join(t.TempDir(), "x.cmd")
	if err := os.WriteFile(bat, []byte("@echo off\r\necho %*\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	defer m.CloseAll()
	for _, arg := range []string{`a" & echo x & "b`, "two\nlines", "%PATH%"} {
		if _, err := m.Start(Spec{Dir: t.TempDir(), Argv: []string{bat, arg}}); err == nil {
			t.Errorf("%q was passed to a batch file", arg)
		}
	}
	tm, err := m.Start(Spec{Dir: t.TempDir(), Argv: []string{bat, "plain words"}})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, tm)
	if tm.ExitCode() != 0 {
		t.Errorf("exit %d", tm.ExitCode())
	}
}

func TestNPMShimRunsNodeOnItsScript(t *testing.T) {
	dir := t.TempDir()
	shim := filepath.Join(dir, "tool.cmd")
	body := "@ECHO off\r\n\"%_prog%\"  \"%dp0%\\node_modules\\tool\\cli.js\" %*\r\n"
	script := filepath.Join(dir, "node_modules", "tool", "cli.js")
	if err := os.MkdirAll(filepath.Dir(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{shim: body, script: "", filepath.Join(dir, "node.exe"): ""} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	node, got, ok := npmScript(shim)
	if !ok || got != script || node != filepath.Join(dir, "node.exe") {
		t.Errorf("npmScript = %q, %q, %v", node, got, ok)
	}
}
