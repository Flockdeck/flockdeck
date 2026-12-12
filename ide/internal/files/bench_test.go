package files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// bigTree is a checkout of dirs folders of per files each, made once per
// benchmark.
func bigTree(b *testing.B, dirs, per int) string {
	b.Helper()
	root := b.TempDir()
	for d := range dirs {
		dir := filepath.Join(root, fmt.Sprintf("pkg%04d", d))
		if err := os.Mkdir(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		for f := range per {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%03d.go", f)), nil, 0o600); err != nil {
				b.Fatal(err)
			}
		}
	}
	return root
}

// The command box's list of a checkout of 20,000 files, with the state folder
// protected as the host has it.
func BenchmarkNames(b *testing.B) {
	root := bigTree(b, 400, 50)
	Protect(b.TempDir())
	b.Cleanup(func() { Protect(filepath.Join(b.TempDir(), "none")) })
	b.ResetTimer()
	for b.Loop() {
		res, err := Names(context.Background(), root)
		if err != nil || len(res.Paths) != 20000 {
			b.Fatalf("%d %v", len(res.Paths), err)
		}
	}
}

// The same list with no state folder to keep out: what walking costs alone.
func BenchmarkNamesUnprotected(b *testing.B) {
	root := bigTree(b, 400, 50)
	b.ResetTimer()
	for b.Loop() {
		if res, err := Names(context.Background(), root); err != nil || len(res.Paths) != 20000 {
			b.Fatalf("%d %v", len(res.Paths), err)
		}
	}
}

// One poll of a watched checkout whose client has 400 folders of 50 files
// open, with the state folder protected as the host has it. The watcher's
// lock is held for all of it.
func BenchmarkWatcherPoll(b *testing.B) {
	root := bigTree(b, 400, 50)
	Protect(b.TempDir())
	b.Cleanup(func() { Protect(filepath.Join(b.TempDir(), "none")) })
	w := NewWatcher(func(proto.FilesChanged) {})
	c := proto.CheckoutParams{ProjectID: "p"}
	w.Watch(c, root, context.Background())
	for d := range 400 {
		w.Seen(c, fmt.Sprintf("pkg%04d", d))
	}
	b.ResetTimer()
	for b.Loop() {
		w.Poll()
	}
}
