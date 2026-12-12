package history

import (
	"testing"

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
		changed, err := Checkouts{}.Modified(root)
		if err != nil || len(changed) != 0 {
			b.Fatalf("%d changed, %v", len(changed), err)
		}
	}
}
