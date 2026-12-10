package checks

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Checks run the system's cmd.exe, not whichever cmd is first on PATH.
func TestChecksRunTheSystemsCmd(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cmd := shell("echo hi")
	want := filepath.Join(sysproc.SystemRoot(), "System32", "cmd.exe")
	if !strings.EqualFold(cmd.Path, want) || cmd.Err != nil {
		t.Fatalf("runs %q (%v), want %q", cmd.Path, cmd.Err, want)
	}
}
