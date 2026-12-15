package gitx

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Past the cap, the start of what git wrote is kept and said to be cut;
// under it, all of it, not cut.
func TestReadOnlyPrefixKeepsTheStart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	big := strings.Repeat("a line of the file\n", 20000)
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := ReadOnly(ctx, dir, "hash-object", "-w", "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	id = strings.TrimSpace(id)
	out, cut, err := ReadOnlyPrefix(ctx, dir, 64<<10, "cat-file", "blob", id)
	if err != nil || !cut || len(out) > 64<<10 || !strings.HasPrefix(big, out) {
		t.Fatalf("cut %v, %d bytes, %v", cut, len(out), err)
	}
	out, cut, err = ReadOnlyPrefix(ctx, dir, len(big)+1, "cat-file", "blob", id)
	if err != nil || cut || out != big {
		t.Fatalf("whole: cut %v, %d bytes, %v", cut, len(out), err)
	}
}
