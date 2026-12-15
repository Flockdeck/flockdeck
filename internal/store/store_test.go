package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/heldfile"
)

// skipUnlessRootsFold skips a test on the platforms where a root is hashed
// exactly as it is spelled, and so where the old and new layout names can
// never differ.
func skipUnlessRootsFold(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("roots are only folded where the filesystem folds case")
	}
}

// modTime is the file's own record of when it was last written, used below to
// tell a write that did not happen from one that wrote the same bytes again.
func modTime(t *testing.T, path string) time.Time {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fi.ModTime()
}

// TestASaveWaitsOutAHoldOnTheFileItReplaces checks a save survives another
// process keeping the file for longer than a moment.
//
// On Windows a rename cannot replace a file anything else has open, whatever
// sharing either side asked for, so every read the other instance makes of a
// layout stops this one saving it. Those holds are usually gone by the first
// retry, but the tail is long, and past the end of the retries the save is not
// slow: it is lost, and with it the tabs it was carrying.
func TestASaveWaitsOutAHoldOnTheFileItReplaces(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows lets an open file stand in the way of the rename that replaces it")
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "layout.json")
	if err := os.WriteFile(dst, []byte("old"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	src := filepath.Join(dir, "layout.json.tmp1")
	if err := os.WriteFile(src, []byte("new"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	// The other instance, reading the layout it is about to restore from.
	held, err := os.Open(dst)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	const hold = 400 * time.Millisecond
	go func() {
		time.Sleep(hold)
		held.Close()
	}()

	start := time.Now()
	if err := renameWithRetry(src, dst); err != nil {
		t.Fatalf("the save was lost to a %v hold on the file: %v", hold, err)
	}
	if waited := time.Since(start); waited < hold {
		t.Errorf("the rename reported success after %v, but the file was held for %v", waited, hold)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "new" {
		t.Errorf("file holds %q, %v; want the saved contents", got, err)
	}
}

// TestARenameThatCannotWorkIsNotWaitedOut is the other side of the budget: a
// failure that is not contention has to come back at once, or every save in a
// broken state directory would sit out the whole budget before saying so.
func TestARenameThatCannotWorkIsNotWaitedOut(t *testing.T) {
	dir := t.TempDir()
	start := time.Now()
	err := renameWithRetry(filepath.Join(dir, "was-never-written"), filepath.Join(dir, "dst"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("renaming a source that is not there gave %v, want a not-exist error", err)
	}
	if waited := time.Since(start); waited > heldfile.Budget/2 {
		t.Errorf("it waited %v before reporting a failure that was never going to change", waited)
	}
}

// isolateConfig points the user's config directory at a folder of the test's
// own.
func isolateConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)         // Windows
	t.Setenv("XDG_CONFIG_HOME", dir) // Linux
	t.Setenv("HOME", dir)            // macOS and fallback
}

// TestWriteAtomicReplacesRatherThanOverwrites checks a shorter write leaves
// none of the longer one it replaced, and that a write that cannot be done
// reports it and leaves no debris. Writing over a file in place would pass the
// first of those only by accident.
func TestWriteAtomicReplacesRatherThanOverwrites(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")

	long := []byte(`{"open":["/repo/a","/repo/b","/repo/c"]}`)
	short := []byte(`{"open":[]}`)
	if err := writeAtomic(p, long); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := writeAtomic(p, short); err != nil {
		t.Fatalf("second write: %v", err)
	}
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != string(short) {
		t.Errorf("file holds %q, want exactly %q", got, short)
	}

	if err := writeAtomic(filepath.Join(dir, "no-such-dir", "state.json"), short); err == nil {
		t.Error("writing into a directory that does not exist should have failed")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Errorf("directory holds %v, want only the state file", entries)
	}
}

// A disk that fills part way through a save leaves the file as it was, and no
// part of the new one beside it.
func TestAFullDiskLeavesTheFileAsItWas(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sessions.json")
	old := []byte(`{"sessions":["a"]}`)
	if err := writeAtomic(p, old); err != nil {
		t.Fatal(err)
	}
	full := errors.New("no space left on device")
	writeFile = func(f *os.File, b []byte) (int, error) {
		n, _ := f.Write(b[:len(b)/2])
		return n, full
	}
	t.Cleanup(func() { writeFile = (*os.File).Write })
	if err := writeAtomic(p, []byte(`{"sessions":["a","b","c"]}`)); !errors.Is(err, full) {
		t.Fatalf("got %v, want the disk's error", err)
	}
	if got, _ := os.ReadFile(p); string(got) != string(old) {
		t.Errorf("the file holds %q, want %q", got, old)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the directory holds %v, want only the file", entries)
	}
}
