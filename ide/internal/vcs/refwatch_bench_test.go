package vcs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// fakeRefs is a git folder with branches loose branch files, as refFiles
// reads it; nothing in it is git's.
func fakeRefs(tb testing.TB, branches int) string {
	tb.Helper()
	common := tb.TempDir()
	heads := filepath.Join(common, "refs", "heads", "team")
	if err := os.MkdirAll(heads, 0o700); err != nil {
		tb.Fatal(err)
	}
	for _, name := range []string{"HEAD", "packed-refs"} {
		if err := os.WriteFile(filepath.Join(common, name), []byte("x"), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	for i := range branches {
		if err := os.WriteFile(filepath.Join(heads, fmt.Sprintf("b%04d", i)), []byte("0123456789abcdef0123456789abcdef01234567\n"), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	return common
}

// One look at a repository with 500 loose branches, as each poll makes of
// every tracked project every two seconds.
func BenchmarkRefFiles(b *testing.B) {
	common := fakeRefs(b, 500)
	for b.Loop() {
		if got := refFiles(common); len(got) != 502 {
			b.Fatal(len(got))
		}
	}
}

// On Windows refFiles takes each branch's size and time from its folder's
// listing. A Stat of each, as before, took 27 ms for 500 branches against
// 0.76 ms, and made 1255 allocations for 200 against 855: the allocations
// are what a test can count. Elsewhere the listing has no times, and each
// entry is asked either way.
func TestRefFilesStatNoBranchAgain(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows lists a file's time with its folder")
	}
	common := fakeRefs(t, 200)
	if n := testing.AllocsPerRun(3, func() { refFiles(common) }); n > 5*200 {
		t.Errorf("%.0f allocations for 200 branches", n)
	}
}
