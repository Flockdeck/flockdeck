package vcs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The benchmarks here measure a project folder of 30 repositories, as
// gittest.ManyReposFolder makes it. Run them alone: each starts git many
// times.

// manyDirs is the folder of each repository of the folder.
func manyDirs(root string) []string {
	dirs := make([]string, gittest.ManyRepos)
	for i := range dirs {
		dirs[i] = filepath.Join(root, filepath.FromSlash(gittest.ManyRepoPath(i)))
	}
	return dirs
}

// Opening the project as Changes does: vcs.repos, then the status of the
// first repository, which shows the first group. Each look is a watcher that
// has not seen the folder.
func BenchmarkManyReposOpenFirstGroup(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	dirs := manyDirs(root)
	for b.Loop() {
		w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
		if got := w.Track("p", root); len(got) != gittest.ManyRepos {
			b.Fatalf("tracked %d repositories", len(got))
		}
		if _, err := Status(ctx, "p", dirs[0]); err != nil {
			b.Fatal(err)
		}
	}
}

// Every group of Changes: the status of each of the 30 repositories.
func BenchmarkManyReposStatusAll(b *testing.B) {
	dirs := manyDirs(gittest.ManyReposFolder(b))
	for b.Loop() {
		for _, dir := range dirs {
			if _, err := Status(ctx, "p", dir); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// The status of the large repository whose file just changed, which is what
// the client reads again after files.changed names it.
func BenchmarkManyReposStatusAfterChange(b *testing.B) {
	dir := manyDirs(gittest.ManyReposFolder(b))[0]
	path := filepath.Join(dir, filepath.FromSlash(gittest.ManyLargeFile))
	was, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = os.WriteFile(path, was, 0o600) })
	n := 0
	for b.Loop() {
		n++
		if err := os.WriteFile(path, append(was, byte('0'+n%10)), 0o600); err != nil {
			b.Fatal(err)
		}
		res, err := Status(ctx, "p", dir)
		if err != nil || len(res.Changes) != 1 {
			b.Fatalf("%d changes, %v", len(res.Changes), err)
		}
	}
}

// What the ref watcher does in a minute at idle: a poll every refPollEvery,
// with the folder looked through again every repoRescan, on a clock moved on
// by hand rather than waited for. Nothing changes, so nothing is reported.
// held is the memory the watcher keeps for the folder.
func BenchmarkManyReposRefWatcherMinute(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	at := time.Now()
	reported := 0
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	w := NewRefWatcher(func(proto.CheckoutParams) { reported++ }, func(string) { reported++ })
	w.now = func() time.Time { return at }
	if got := w.Track("p", root); len(got) != gittest.ManyRepos {
		b.Fatalf("tracked %d repositories", len(got))
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	for b.Loop() {
		for range time.Minute / refPollEvery {
			at = at.Add(refPollEvery)
			w.Poll()
		}
	}
	if reported != 0 {
		b.Fatalf("%d reports at idle", reported)
	}
	// Reported after the loop, which clears what was reported before it.
	b.ReportMetric(float64(after.HeapAlloc)-float64(before.HeapAlloc), "B-held")
}

// The forecast's read of every repository of the folder, as the client asks
// for it with vcs.worktrees.list: each repository's worktrees, and the
// forecast of those that differ.
func BenchmarkManyReposWorktreesAll(b *testing.B) {
	dirs := manyDirs(gittest.ManyReposFolder(b))
	for b.Loop() {
		for _, dir := range dirs {
			trees, err := Worktrees(ctx, dir, nil)
			if err != nil {
				b.Fatal(err)
			}
			if _, _, err := Forecast(ctx, dir, trees); err != nil {
				b.Fatal(err)
			}
		}
	}
}
