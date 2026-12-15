package files

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Composing turns accents stored as separate characters (NFD) into the
// single characters git on macOS reports (NFC), and leaves a name that has
// none alone.
func TestComposedIsHowGitOnMacOSNamesAFile(t *testing.T) {
	for in, want := range map[string]string{
		"café.txt":         "café.txt",
		"café.txt":          "café.txt",
		"plain.txt":         "plain.txt",
		"résumé/café.md": "résumé/café.md",
		"가":                "가", // Hangul jamo
	} {
		if got := composed(in); got != want {
			t.Errorf("composed(%q) = %q, want %q", in, got, want)
		}
	}
}

// composing turns the macOS behaviour on for one test, on any system. The
// tests that use it do not run in parallel.
func composing(t *testing.T) {
	was := precompose
	precompose = true
	t.Cleanup(func() { precompose = was })
}

// A file stored decomposed, in a folder stored decomposed, is listed by the
// tree, find, search, a replace preview and the watcher under its composed
// name, as git status names it, and that name opens, saves, copies, renames
// and deletes the stored file: never a second file, never "not found".
func TestAFileStoredDecomposedIsListedAndFoundComposed(t *testing.T) {
	composing(t)
	dir := t.TempDir()
	storedDir, storedFile := "résumé", "café.txt"
	shownDir, shownFile := "résumé", "café.txt"
	if err := os.MkdirAll(filepath.Join(dir, storedDir), 0o700); err != nil {
		t.Fatal(err)
	}
	stored := filepath.Join(dir, storedDir, storedFile)
	if err := os.WriteFile(stored, []byte("needle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := shownDir + "/" + shownFile

	top, err := Tree(dir, "")
	if err != nil || len(top.Entries) != 1 || top.Entries[0].Name != shownDir {
		t.Fatalf("tree: %v %+v", err, top.Entries)
	}
	inner, err := Tree(dir, shownDir)
	if err != nil || len(inner.Entries) != 1 || inner.Entries[0].Name != shownFile {
		t.Fatalf("tree of the folder: %v %+v", err, inner.Entries)
	}
	var found bytes.Buffer
	if err := Find(context.Background(), dir, "café", &found); err != nil || strings.TrimSpace(found.String()) != `"`+path+`"` {
		t.Fatalf("find: %v %q", err, found.String())
	}
	var hits bytes.Buffer
	if err := Search(context.Background(), dir, Query{Text: "needle"}, &hits); err != nil {
		t.Fatal(err)
	}
	var hit proto.SearchHit
	if err := json.NewDecoder(&hits).Decode(&hit); err != nil || hit.Path != path {
		t.Fatalf("search: %v %+v", err, hit)
	}
	preview, err := PreviewReplace(context.Background(), dir, Replacement{Query: Query{Text: "needle"}, With: "pin"})
	if err != nil || len(preview.Files) != 1 || preview.Files[0].Path != path {
		t.Fatalf("replace preview: %v %+v", err, preview.Files)
	}
	snap, ok := snapshot(dir, shownDir, nil)
	if _, listed := snap[shownFile]; !ok || !listed {
		t.Fatalf("the watcher sees %v", snap)
	}

	data, version, err := Read(dir, path)
	if err != nil || string(data) != "needle\n" {
		t.Fatalf("read: %v %q", err, data)
	}
	if err := Write(dir, path, version, []byte("saved\n")); err != nil {
		t.Fatalf("save: %v", err)
	}
	if got, _ := os.ReadFile(stored); string(got) != "saved\n" {
		t.Fatalf("the stored file has %q", got)
	}
	if err := Create(dir, path, proto.KindFile, []byte("other")); err == nil {
		t.Fatal("made a second file of the same name")
	}
	if err := Copy(dir, path, shownDir+"/copy.txt"); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if err := Rename(dir, path, shownDir+"/plain.txt"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := os.Lstat(stored); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the stored file is still there: %v", err)
	}
	if err := Delete(dir, shownDir); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

// Without composing, as on Windows and Linux, a name is listed as stored, and
// a composed name does not open a file stored decomposed: there they are two
// names, and may be two files.
func TestWithoutComposingNamesAreListedAsStored(t *testing.T) {
	if precompose {
		t.Skip("names are composed here")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "café.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	tree, err := Tree(dir, "")
	if err != nil || !slices.ContainsFunc(tree.Entries, func(e proto.Entry) bool { return e.Name == "café.txt" }) {
		t.Fatalf("tree: %v %+v", err, tree.Entries)
	}
	if _, _, err := Read(dir, "café.txt"); err == nil {
		t.Fatal("the composed name opened the decomposed file")
	}
}
