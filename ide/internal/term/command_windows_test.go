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

// cmd.exe reads & and ^ in the batch file's own path as commands unless the
// path is quoted, and a path holds them only when it has no space to make
// syscall.EscapeArg quote it.
func TestABatchFileRunsFromAFolderNamedWithCmdsCharacters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a&b^c(d)")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	bat := filepath.Join(dir, "x.cmd")
	if err := os.WriteFile(bat, []byte("@echo ran>\""+ran+"\"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	defer m.CloseAll()
	tm, err := m.Start(Spec{Dir: t.TempDir(), Argv: []string{bat, "plain"}})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, tm)
	if _, err := os.Stat(ran); err != nil {
		t.Errorf("the batch file did not run: exit %d", tm.ExitCode())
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

// A batch file runs in a checkout, whose own programs it must not find.
func TestABatchFileDoesNotRunTheFoldersProgram(t *testing.T) {
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "")
	os.Unsetenv("NoDefaultCurrentDirectoryInExePath") // as the user's environment is
	bin, dir := t.TempDir(), t.TempDir()
	bat := filepath.Join(bin, "x.cmd")
	ran := filepath.Join(bin, "ran")
	for path, text := range map[string]string{
		bat:                                 "@echo off\r\ncall probetool\r\nexit /b 0\r\n",
		filepath.Join(dir, "probetool.cmd"): "@echo ran>\"" + ran + "\"\r\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager()
	defer m.CloseAll()
	tm, err := m.Start(Spec{Dir: dir, Argv: []string{bat}})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, tm)
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the folder's probetool.cmd ran")
	}
}
