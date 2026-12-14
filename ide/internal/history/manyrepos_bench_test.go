package history

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
)

// The benchmarks here measure a project folder of 30 repositories, as
// gittest.ManyReposFolder makes it. Run them alone: each starts git many
// times.

// What one sweep of local history asks git of the folder, with nothing
// changed: which tracked files of each repository differ from its commit.
func BenchmarkManyReposSweep(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	for b.Loop() {
		changed, err := Checkouts{}.Modified(root, "")
		if err != nil || len(changed) != 0 {
			b.Fatalf("%d changed, %v", len(changed), err)
		}
	}
}

// Ten minutes of local history sweeps of the folder, on a clock moved on by
// hand, while a session edits one file of one repository every round and
// the other 29 stay as they are.
func BenchmarkManyReposSweepTenMinutes(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	path := filepath.Join(root, filepath.FromSlash(gittest.ManyRepoPath(gittest.ManyLarge)), "pkg000", "file000.go")
	was, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = os.WriteFile(path, was, 0o600) })
	for b.Loop() {
		store, err := OpenDisk(b.TempDir())
		if err != nil {
			b.Fatal(err)
		}
		now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
		book := Open(Options{Store: store, Source: Checkouts{}, Now: func() time.Time { return now }, Limits: func() Limits { return Limits{Age: time.Hour, Bytes: 1 << 30} }})
		for round := range 10 * time.Minute / sweepEvery {
			if err := os.WriteFile(path, fmt.Appendf(append([]byte(nil), was...), "// %d\n", round), 0o600); err != nil {
				b.Fatal(err)
			}
			book.sweepDue(context.Background(), []string{root})
			now = now.Add(sweepEvery)
		}
	}
}
