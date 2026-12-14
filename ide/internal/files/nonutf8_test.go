package files

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// On Linux a name can be any bytes. One that is not UTF-8 shows with U+FFFD,
// which names a different file, so an action on such a path is refused rather
// than reaching that file.
func TestADeleteOfAReplacementCharacterPathIsRefused(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("only Linux keeps a name that is not UTF-8 on disk")
	}
	dir := t.TempDir()
	for _, name := range []string{"caf\xe9.txt", "caf�.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Delete(dir, "caf�.txt"); err == nil {
		t.Fatal("deleted a file by a name the window cannot tell from another")
	}
	if _, err := os.Stat(filepath.Join(dir, "caf�.txt")); err != nil {
		t.Fatal("the other file was deleted")
	}
}

// The check itself, which every path from the window passes, on any system.
func TestCleanRefusesNamesThatAreNotUTF8(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"caf�.txt", "dir/�", "caf\xe9.txt"} {
		if _, err := Clean(p); err == nil {
			t.Errorf("%q was taken", p)
		}
	}
	if _, err := Clean("café.txt"); err != nil {
		t.Error(err)
	}
}
