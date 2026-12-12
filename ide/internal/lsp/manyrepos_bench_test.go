package lsp

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
)

// The benchmarks here measure a project folder of 30 repositories, as
// gittest.ManyReposFolder makes it. Run them alone: each starts git many
// times.

// The workspace folders a server for the folder starts with: one for each
// repository.
func BenchmarkManyReposWorkspaceFolders(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	for b.Loop() {
		if got := workspaceFolders(root); len(got) != gittest.ManyRepos {
			b.Fatal(len(got))
		}
	}
}

// One look for changes on disk by a Go server of the folder, as the tick
// makes every ScanEvery to every tenth of that while files are open, with
// nothing changed since the last.
func BenchmarkManyReposScan(b *testing.B) {
	root := gittest.ManyReposFolder(b)
	m := &Manager{}
	s := &server{dir: root, lang: languageOf("a.go")}
	if ran, _ := m.scan(context.Background(), s, 0); !ran {
		b.Fatal("the first look did not run")
	}
	for b.Loop() {
		if ran, changed := m.scan(context.Background(), s, 0); !ran || changed {
			b.Fatalf("ran %v, changed %v", ran, changed)
		}
	}
	b.ReportMetric(float64(len(s.seen)), "files")
}
