package lsp

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// A checkout opened through a junction: a server names its files by the real
// folder, which relative read as outside the checkout, so a rename or quick fix
// there was refused.
func TestAServersRealPathIsInAProjectOpenedThroughAJunction(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(base, "opened")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", opened, real).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	} else if err := os.Symlink(real, opened); err != nil {
		t.Fatal(err)
	}
	if p, ok := relative(opened, toURI(filepath.Join(real, "pkg", "a.go"))); !ok || p != "pkg/a.go" {
		t.Fatalf("got %q, %v", p, ok)
	}
	if p, ok := relative(opened, toURI(filepath.Join(base, "other.go"))); ok {
		t.Fatalf("a file outside was read as %q", p)
	}
	if _, ok := relative(opened, toURI(real)); ok {
		t.Fatal("the checkout itself was read as a file in it")
	}
}
