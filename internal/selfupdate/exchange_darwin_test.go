package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
)

// The system's swap trades two folders' contents under their names.
func TestTheSystemSwapsTwoFolders(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	writeTree(t, a, map[string]string{"f": "a"})
	writeTree(t, b, map[string]string{"f": "b"})
	if err := exchange(a, b); err != nil {
		t.Fatalf("exchange: %v", err)
	}
	for dir, want := range map[string]string{a: "b", b: "a"} {
		if got, _ := os.ReadFile(filepath.Join(dir, "f")); string(got) != want {
			t.Errorf("%s holds %q, want %q", filepath.Base(dir), got, want)
		}
	}
}
