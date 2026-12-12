package files

import (
	"context"
	"io"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
)

// The benchmarks here measure a project folder of 30 repositories, as
// gittest.ManyReposFolder makes it. Run them alone: each starts git many
// times.

// vcs.repos, and every rescan of the ref watcher and the language servers:
// looking through the folder for its repositories.
func BenchmarkManyReposRepos(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	for b.Loop() {
		if got := Repos(root); len(got) != gittest.ManyRepos {
			b.Fatal(len(got))
		}
	}
}

// The search box's list of every file of the folder, from which the client
// builds its index of names, and which each language server's look for
// changes on disk reads too.
func BenchmarkManyReposNames(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	var n int
	for b.Loop() {
		res, err := Names(context.Background(), root)
		if err != nil || res.Truncated {
			b.Fatalf("%d names, cut %v, %v", len(res.Paths), res.Truncated, err)
		}
		n = len(res.Paths)
	}
	b.ReportMetric(float64(n), "names")
}

// Searching the text of every file of the folder for a word that is in none.
func BenchmarkManyReposSearch(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	for b.Loop() {
		if err := Search(context.Background(), root, Query{Text: "nowhere-to-be-found"}, io.Discard); err != nil {
			b.Fatal(err)
		}
	}
}
