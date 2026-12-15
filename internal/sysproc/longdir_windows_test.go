package sysproc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// What Windows really does with a folder over MaxDir.
func TestWindowsRefusesAFolderOverTheLimit(t *testing.T) {
	d := t.TempDir()
	deep := filepath.Join(d, strings.Repeat("x", MaxDir-len(d)))
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(SystemRoot(), "System32", "cmd.exe"), "/c", "exit")
	NoWindow(cmd)
	cmd.Dir = deep
	err := StartError(runtime.GOOS, deep, cmd.Run())
	if !errors.Is(err, errDirectory) || !strings.Contains(err.Error(), "shorter path") {
		t.Errorf("%d characters: %v", len(deep), err)
	}
}
