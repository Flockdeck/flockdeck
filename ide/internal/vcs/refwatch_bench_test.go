package vcs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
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

// tenRepos is a project folder that holds ten repositories, each with one
// commit, and 100 folders of loose files beside them.
func tenRepos(b *testing.B) string {
	b.Helper()
	root := b.TempDir()
	for i := range 10 {
		dir := filepath.Join(root, fmt.Sprintf("repo%02d", i))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		git(b, dir, "init", "-q", "--initial-branch=main")
		write(b, dir, "a.txt", "one\n")
		git(b, dir, "add", "-A")
		git(b, dir, "commit", "-q", "-m", "first")
	}
	for i := range 100 {
		write(b, root, fmt.Sprintf("loose%03d/notes.md", i), "notes\n")
	}
	return root
}

// One poll of a project folder of ten repositories, as the watcher makes
// every two seconds: the ref files of each, with no rescan of the folder.
func BenchmarkRefWatcherPollTenRepos(b *testing.B) {
	root := tenRepos(b)
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
	if got := w.Track("p", root); len(got) != 10 {
		b.Fatalf("tracked %d repositories", len(got))
	}
	for b.Loop() {
		w.Poll()
	}
}

// Looking through the folder for its repositories, as Track does every
// repoRescan.
func BenchmarkReposTenRepos(b *testing.B) {
	root := tenRepos(b)
	for b.Loop() {
		if got := files.Repos(root); len(got) != 10 {
			b.Fatal(len(got))
		}
	}
}

// The status of every repository of the folder, as Changes reads one and
// the Repository list's ten would cost if each were read.
func BenchmarkStatusTenRepos(b *testing.B) {
	root := tenRepos(b)
	dirs, _ := filepath.Glob(filepath.Join(root, "repo*"))
	for b.Loop() {
		for _, dir := range dirs {
			if _, err := Status(ctx, "p", dir); err != nil {
				b.Fatal(err)
			}
		}
	}
}
