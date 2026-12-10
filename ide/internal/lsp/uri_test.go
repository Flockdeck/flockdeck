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

// On Windows and macOS, Main.go and main.go are one file, but were two
// documents for the server, each opened and edited apart.
func TestOneFileIsOneDocumentWhateverItsCase(t *testing.T) {
	if !caseless {
		t.Skip("the file system takes letter case to matter")
	}
	r := newRig(t, Options{})
	r.sync("Main.go", "one\n")
	r.sync("main.go", "two\n")
	docs := func() []string {
		r.m.mu.Lock()
		defer r.m.mu.Unlock()
		var out []string
		for _, s := range r.m.servers {
			for p := range s.docs {
				out = append(out, p)
			}
		}
		return out
	}
	if got := docs(); len(got) != 1 || got[0] != "main.go" {
		t.Fatalf("documents %v, want [main.go]", got)
	}
	if err := r.m.CloseDoc(r.conn, in("MAIN.GO")); err != nil {
		t.Fatal(err)
	}
	if got := docs(); len(got) != 0 {
		t.Fatalf("still open: %v", got)
	}
}
