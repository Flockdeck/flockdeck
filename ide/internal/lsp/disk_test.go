package lsp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A change the file watcher sees reaches the server as the watcher reports
// it, without waiting for the tick's next look at the disk.
func TestTheWatchersChangesReachTheServerAtOnce(t *testing.T) {
	r := newRig(t, Options{Tick: time.Hour, ScanEvery: time.Hour})
	r.sync("main.go", "x")
	r.hover("main.go") // the first look
	first := r.scanned()
	r.write("added.go", "y")
	r.write("notes.txt", "not code")
	if err := os.Remove(filepath.Join(r.dir, "other.go")); err != nil {
		t.Fatal(err)
	}
	r.m.FilesChanged(proto.FilesChanged{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Paths: []string{"added.go", "notes.txt", "other.go"}})
	r.m.FilesChanged(proto.FilesChanged{CheckoutParams: proto.CheckoutParams{ProjectID: "other"}, Paths: []string{"main.go"}})
	h := r.hover("main.go")
	if !strings.Contains(h, "1 added.go") || !strings.Contains(h, "3 other.go") || strings.Contains(h, "notes") {
		t.Fatalf("the server heard %q", h)
	}
	if !r.scanned().Equal(first) {
		t.Fatal("the disk was looked at again; the test cannot tell the watcher's report from it")
	}
}

// The tick's look lists the checkout's files, which runs git, the first time
// only and when a folder gained or lost an entry. Otherwise it reads each
// folder once, which still sees a file changed in place.
func TestTheLookListsTheFilesOnlyWhenAFolderChanged(t *testing.T) {
	dir := t.TempDir()
	gittest.Run(t, dir, "init", "-q")
	for name, text := range map[string]string{"main.go": "package main\n", "pkg/a.go": "package pkg\n", "README.md": "x\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := &Manager{}
	s := &server{dir: dir, lang: languageOf("a.go")}
	// The git commands that list files: the workspace folders are looked for
	// at each look too, which asks git whether the folder is a repository.
	look := func() (changed bool, runs []string) {
		for _, r := range gittest.Runs(t, func() {
			var ran bool
			if ran, changed = m.scan(context.Background(), s, 0); !ran {
				t.Fatal("the look did not run")
			}
		}) {
			if strings.Contains(r, "ls-files") {
				runs = append(runs, r)
			}
		}
		return changed, runs
	}
	if _, runs := look(); len(runs) == 0 {
		t.Fatal("the first look did not list the files")
	}
	if changed, runs := look(); changed || len(runs) != 0 {
		t.Fatalf("nothing changed: changed %v, git %v", changed, runs)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "pkg", "a.go"), later, later); err != nil {
		t.Fatal(err)
	}
	if changed, runs := look(); !changed || len(runs) != 0 {
		t.Fatalf("a file changed in place: changed %v, git %v", changed, runs)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "b.go"), []byte("package pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, runs := look(); !changed || len(runs) == 0 {
		t.Fatalf("a file was added: changed %v, git %v", changed, runs)
	}
	if _, ok := s.seen["pkg/b.go"]; !ok {
		t.Fatalf("the added file is not watched: %v", s.seen)
	}
}
