package state

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestTheFolderIsCheckedWithoutLeavingAnythingBehind(t *testing.T) {
	dir := t.TempDir()
	f := Folder{Dir: dir}
	if err := f.Writable(); err != nil {
		t.Fatalf("Writable: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("Writable left %v behind", left)
	}
	if free, err := f.Free(); err != nil || free == 0 {
		t.Fatalf("Free() = %d, %v", free, err)
	}
	if err := (Folder{Dir: filepath.Join(dir, "missing")}).Writable(); err == nil {
		t.Fatal("a missing folder was said to be writable")
	}
}

func TestAFolderOthersCanOpenIsNotPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits for this")
	}
	dir := t.TempDir()
	for mode, want := range map[os.FileMode]bool{0o700: true, 0o755: false} {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		if got, err := (Folder{Dir: dir}).Private(); err != nil || got != want {
			t.Errorf("mode %o: Private() = %v, %v; want %v", mode, got, err, want)
		}
	}
}
