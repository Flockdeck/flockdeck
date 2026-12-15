package gitx

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A host stopped part way leaves its scratch stores and copied indexes in
// the temporary folder. The next sweeps the ones nothing has touched for the
// age given, and leaves new ones, its own, and anything else's.
func TestSweepTempTakesOnlyOldFoldersOfGits(t *testing.T) {
	root := t.TempDir()
	was := tempRoot
	tempRoot = func() string { return root }
	t.Cleanup(func() { tempRoot = was })

	old := time.Now().Add(-2 * time.Hour)
	folder := func(name string, at time.Time) string {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "index")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{file, dir} {
			if err := os.Chtimes(p, at, at); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	staleIndex := folder(indexPrefix+"1", old)
	staleRadar := folder(scratchPrefix+"1", old)
	fresh := folder(indexPrefix+"2", time.Now())
	other := folder("someone-else-1", old)
	// A folder in which work has just written a file, though the folder is old.
	working := folder(scratchPrefix+"2", old)
	if err := os.WriteFile(filepath.Join(working, "idx-new"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(working, old, old); err != nil {
		t.Fatal(err)
	}
	// This process's own, which has not been written to for a while.
	ours, err := makeTemp(indexPrefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dropTemp(ours) })
	if err := os.Chtimes(ours, old, old); err != nil {
		t.Fatal(err)
	}

	if n := SweepTemp(time.Hour); n != 2 {
		t.Errorf("swept %d folders, want 2", n)
	}
	for _, dir := range []string{staleIndex, staleRadar} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s is still there", filepath.Base(dir))
		}
	}
	for _, dir := range []string{fresh, other, working, ours} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("%s was taken: %v", filepath.Base(dir), err)
		}
	}
}
